<script lang="ts">
  import { api, coverUrl, type Recommendation, type Track, type VibeResponse } from '../lib/api'
  import { fmtMs } from '../lib/format'
  import { player } from '../lib/player.svelte'
  import { router } from '../lib/router.svelte'
  import Telemetry from '../components/Telemetry.svelte'
  import TrackTable from '../components/TrackTable.svelte'

  let prompt = $state('')
  let busy = $state(false)
  let error = $state<string | null>(null)
  let result = $state<VibeResponse | null>(null)
  let recent = $state<Track[]>([])
  let saving = $state(false)
  let recommendations = $state<Recommendation[]>([])
  let refreshingRecs = $state(false)

  const chips = [
    { label: 'Low energy', add: ' chill' },
    { label: 'High energy', add: ' energetic' },
    { label: 'Slow', add: ' slow' },
    { label: 'Driving', add: ' fast' },
    { label: 'More variety', add: ' diverse' },
  ]

  $effect(() => {
    void (async () => {
      try {
        recent = (await api.tracks(10)).tracks
        recommendations = (await api.recommendations()).recommendations
      } catch {
        /* not fatal */
      }
    })()
  })

  async function refreshRecs() {
    refreshingRecs = true
    try {
      await api.refreshRecommendations()
      recommendations = (await api.recommendations()).recommendations
    } finally {
      refreshingRecs = false
    }
  }

  function playRec(rec: Recommendation) {
    if (rec.tracks.length === 0) return
    player.setQueue(rec.tracks, 0)
  }

  const kindLabel = (kind: Recommendation['kind']) =>
    kind === 'repeat'
      ? 'on repeat'
      : kind === 'rediscover'
        ? 'from your history'
        : kind === 'fresh'
          ? 'new to you'
          : kind === 'genre'
            ? 'genre'
            : kind === 'preset'
              ? 'semantic'
              : 'sonic cluster'

  async function run() {
    const text = prompt.trim()
    if (!text || busy) return
    busy = true
    error = null
    try {
      result = await api.vibe(text, 20)
    } catch (err) {
      error = err instanceof Error ? err.message : 'could not build a mix'
    } finally {
      busy = false
    }
  }

  function addChip(text: string) {
    prompt = `${prompt} ${text}`.trim()
  }

  function playResult() {
    if (!result || result.tracks.length === 0) return
    player.setQueue(result.tracks.map((s) => s.track), 0)
  }

  async function saveAsMix() {
    if (!result || !prompt.trim()) return
    saving = true
    try {
      const { mix } = await api.createMix({
        name: prompt.trim().slice(0, 80),
        promptText: prompt.trim(),
        seedArtistIds: result.seedArtistIds,
        // Preserve the diversity the preview used, or the saved mix would
        // regenerate differently.
        diversityFactor: result.diversity,
        energyMin: undefined,
        energyMax: undefined,
        bpmMin: undefined,
        bpmMax: undefined,
      })
      router.go(`/mixes/${mix.id}`)
    } catch (err) {
      error = err instanceof Error ? err.message : 'could not save the mix'
    } finally {
      saving = false
    }
  }
</script>

<div class="mx-auto max-w-5xl px-4 py-6 sm:px-6">
  <header class="mb-8">
    <h1 class="text-2xl font-semibold tracking-tight text-ink">What are we listening to?</h1>
    <p class="mt-1 text-sm text-ink-dim">
      Describe a mood, name artists, or set a tempo. Soncore builds the sequence and shows its work.
    </p>
  </header>

  <form
    onsubmit={(e) => {
      e.preventDefault()
      void run()
    }}
    class="rounded-2xl border border-line bg-surface-1/60 p-3"
  >
    <div class="flex items-center gap-2">
      <input
        bind:value={prompt}
        placeholder="e.g. ethereal forest folk, late-night Cure, 120-128 bpm"
        class="min-w-0 flex-1 bg-transparent px-2 py-2 text-sm text-ink outline-none placeholder:text-ink-faint"
      />
      <button
        type="submit"
        disabled={busy || !prompt.trim()}
        class="shrink-0 rounded-lg bg-accent px-3 py-2 text-sm font-medium text-surface-0 disabled:opacity-40"
      >
        {busy ? 'Building…' : 'Build'}
      </button>
    </div>

    <div class="mt-2 flex flex-wrap gap-1.5 border-t border-line/60 px-1 pt-2.5">
      {#each chips as chip (chip.label)}
        <button
          type="button"
          onclick={() => addChip(chip.add.trim())}
          class="rounded-full border border-line px-2.5 py-1 text-[11px] text-ink-dim hover:border-accent/40 hover:text-accent"
        >
          {chip.label}
        </button>
      {/each}
    </div>
  </form>

  {#if error}
    <p class="mt-3 text-xs text-red-400">{error}</p>
  {/if}

  {#if recommendations.length > 0}
    <section class="mt-10">
      <div class="mb-3 flex items-baseline justify-between">
        <h2 class="text-sm font-medium text-ink">For You</h2>
        <button
          type="button"
          onclick={refreshRecs}
          disabled={refreshingRecs}
          class="text-[11px] text-ink-faint hover:text-accent disabled:opacity-40"
        >
          {refreshingRecs ? 'Refreshing…' : 'Refresh'}
        </button>
      </div>
      <div class="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-3">
        {#each recommendations as rec (rec.id)}
          <button
            type="button"
            onclick={() => playRec(rec)}
            class="group flex flex-col overflow-hidden rounded-xl border border-line bg-surface-1/50 text-left hover:border-accent/30 hover:bg-surface-2/60"
          >
            {#if rec.coverArt}
              <img
                src={coverUrl(rec.coverArt, 400) ?? ''}
                alt=""
                loading="lazy"
                class="aspect-square w-full object-cover"
              />
            {/if}
            <span class="flex flex-col gap-1 p-3">
              <span class="truncate text-sm text-ink group-hover:text-accent">{rec.name}</span>
              {#if rec.reason}
                <span class="line-clamp-2 text-[11px] leading-snug text-ink-dim">{rec.reason}</span>
              {/if}
              <span class="text-[11px] text-ink-faint">
                {rec.trackCount} tracks · {kindLabel(rec.kind)}
              </span>
            </span>
          </button>
        {/each}
      </div>
      <p class="mt-2 text-[11px] text-ink-faint">
        These are real playlists too — they appear in Symfonium as “For You · …”.
      </p>
    </section>
  {/if}

  {#if result}
    <section class="mt-6">
      <div class="mb-3 flex flex-wrap items-center gap-2">
        <h2 class="text-sm font-medium text-ink">Preview</h2>
        <span class="rounded border border-line px-1.5 py-0.5 font-mono text-[10px] uppercase tracking-wider text-ink-faint">
          {result.space}
        </span>
        {#each result.applied as rule (rule)}
          <span class="rounded-full bg-accent/10 px-2 py-0.5 text-[11px] text-accent">{rule}</span>
        {/each}
        {#if result.unmatched}
          <span class="rounded-full bg-amber-500/10 px-2 py-0.5 text-[11px] text-amber-400">
            No clear signals — try chips or an artist name
          </span>
        {/if}

        <span class="ml-auto flex gap-2">
          <button
            type="button"
            onclick={playResult}
            disabled={result.tracks.length === 0}
            class="rounded-lg bg-accent/15 px-3 py-1.5 text-xs font-medium text-accent hover:bg-accent/25 disabled:opacity-40"
          >
            Play all
          </button>
          <button
            type="button"
            onclick={saveAsMix}
            disabled={saving || result.tracks.length === 0}
            class="rounded-lg border border-line px-3 py-1.5 text-xs text-ink-dim hover:border-accent/40 hover:text-accent disabled:opacity-40"
          >
            {saving ? 'Saving…' : 'Save as mix'}
          </button>
        </span>
      </div>

      <TrackTable tracks={result.tracks.map((s) => s.track)} steps={result.tracks} />
    </section>
  {:else}
    <!-- Sonic seeds: jump straight into a sound -->
    <section class="mt-10">
      <div class="mb-3 flex items-baseline justify-between">
        <h2 class="text-sm font-medium text-ink">Jump back in</h2>
        <button type="button" onclick={() => router.go('/library')} class="text-[11px] text-ink-faint hover:text-accent">
          Library →
        </button>
      </div>
      <div class="grid grid-cols-2 gap-2 sm:grid-cols-4">
        {#each recent.slice(0, 8) as track (track.id)}
          <button
            type="button"
            onclick={() => player.playTrack(track, recent)}
            class="group flex flex-col gap-2 rounded-xl border border-line bg-surface-1/50 p-2.5 text-left hover:border-accent/30 hover:bg-surface-2/60"
          >
            <span class="block truncate text-xs text-ink group-hover:text-accent">{track.title}</span>
            <span class="block truncate text-[11px] text-ink-faint">{track.artist}</span>
            <span class="flex items-center justify-between">
              <Telemetry {track} />
              <span class="font-mono text-[10px] text-ink-faint tabular">{fmtMs(track.durationMs)}</span>
            </span>
          </button>
        {/each}
      </div>
    </section>
  {/if}
</div>
