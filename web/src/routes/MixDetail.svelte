<script lang="ts">
  import { api, type Artist, type Mix, type MixStep } from '../lib/api'
  import { player } from '../lib/player.svelte'
  import { router } from '../lib/router.svelte'
  import TrackTable from '../components/TrackTable.svelte'

  let { id }: { id: string } = $props()

  let mix = $state<Mix | null>(null)
  let steps = $state<MixStep[]>([])
  let space = $state('')
  let artists = $state<Artist[]>([])
  let loading = $state(true)
  let saving = $state(false)
  let playlistId = $state('')
  let publishBusy = $state(false)
  let publishMsg = $state<string | null>(null)
  let error = $state<string | null>(null)
  let dirty = $state(false)

  // Editable copies; the server is the source of truth until Save.
  let name = $state('')
  let diversity = $state(0.45)
  let energyMin = $state<number | null>(null)
  let energyMax = $state<number | null>(null)
  let bpmMin = $state<number | null>(null)
  let bpmMax = $state<number | null>(null)

  $effect(() => {
    const wanted = id
    void load(wanted)
  })

  async function load(mixId: string) {
    loading = true
    error = null
    try {
      const res = await api.mix(mixId, 25)
      mix = res.mix
      steps = res.tracks
      space = res.space
      playlistId = res.playlistId ?? ''
      name = res.mix.name
      diversity = res.mix.diversityFactor
      energyMin = res.mix.energyMin ?? null
      energyMax = res.mix.energyMax ?? null
      bpmMin = res.mix.bpmMin ?? null
      bpmMax = res.mix.bpmMax ?? null
      dirty = false

      if (artists.length === 0) artists = (await api.artists()).artists
    } catch (err) {
      error = err instanceof Error ? err.message : 'could not load the mix'
    } finally {
      loading = false
    }
  }

  async function publish() {
    if (!mix) return
    publishBusy = true
    publishMsg = null
    try {
      const res = await api.publishMix(mix.id)
      playlistId = res.playlistId
      publishMsg = `Published as a Subsonic playlist (${res.trackCount} tracks)`
    } catch (err) {
      publishMsg = err instanceof Error ? err.message : 'publish failed'
    } finally {
      publishBusy = false
    }
  }

  async function unpublish() {
    if (!mix || !confirm('Remove the Subsonic playlist for this mix?')) return
    publishBusy = true
    publishMsg = null
    try {
      await api.unpublishMix(mix.id)
      playlistId = ''
      publishMsg = 'Playlist removed'
    } catch (err) {
      publishMsg = err instanceof Error ? err.message : 'unpublish failed'
    } finally {
      publishBusy = false
    }
  }

  async function refreshPublished() {
    if (!mix) return
    publishBusy = true
    publishMsg = null
    try {
      const res = await api.refreshMix(mix.id)
      publishMsg = `Playlist regenerated (${res.trackCount} tracks)`
      await load(mix.id)
    } catch (err) {
      publishMsg = err instanceof Error ? err.message : 'refresh failed'
    } finally {
      publishBusy = false
    }
  }

  async function save() {
    if (!mix) return
    saving = true
    error = null
    try {
      await api.updateMix(mix.id, {
        name,
        diversityFactor: diversity,
        refreshIntervalMins: mix.refreshIntervalMins,
        energyMin: energyMin ?? undefined,
        energyMax: energyMax ?? undefined,
        bpmMin: bpmMin ?? undefined,
        bpmMax: bpmMax ?? undefined,
      })
      await load(mix.id)
    } catch (err) {
      error = err instanceof Error ? err.message : 'could not save'
    } finally {
      saving = false
    }
  }

  function playAll() {
    if (steps.length === 0) return
    player.setQueue(steps.map((s) => s.track), 0)
  }

  const seedNames = $derived(
    (mix?.seedArtistIds ?? [])
      .map((sid) => artists.find((a) => a.id === sid)?.name)
      .filter(Boolean) as string[],
  )

  function num(e: Event): number | null {
    const raw = (e.currentTarget as HTMLInputElement).value
    return raw === '' ? null : Number(raw)
  }
</script>

<div class="mx-auto max-w-5xl px-4 py-6 sm:px-6">
  <button type="button" onclick={() => router.go('/mixes')} class="mb-4 text-xs text-ink-faint hover:text-accent">
    ← All mixes
  </button>

  {#if error}
    <p class="mb-3 text-xs text-red-400">{error}</p>
  {/if}

  {#if loading || !mix}
    <p class="py-10 text-center text-sm text-ink-faint">Loading…</p>
  {:else}
    <header class="mb-5 flex flex-wrap items-end justify-between gap-3">
      <div class="min-w-0">
        <h1 class="truncate text-2xl font-semibold tracking-tight text-ink">{name || 'Untitled mix'}</h1>
        <p class="mt-1 text-sm text-ink-dim">
          {steps.length} tracks · {space} space
          {#if seedNames.length}· seeds: {seedNames.join(', ')}{/if}
        </p>
      </div>
      <div class="flex flex-wrap items-center gap-2">
        {#if playlistId}
          <span class="rounded-full bg-accent/10 px-2 py-1 text-[11px] text-accent" title={playlistId}>
            In Subsonic
          </span>
          <button
            type="button"
            onclick={refreshPublished}
            disabled={publishBusy}
            class="rounded-lg border border-line px-3 py-1.5 text-xs text-ink-dim hover:border-accent/40 hover:text-accent disabled:opacity-40"
          >
            Refresh playlist
          </button>
          <button
            type="button"
            onclick={unpublish}
            disabled={publishBusy}
            class="rounded-lg border border-line px-3 py-1.5 text-xs text-ink-faint hover:border-red-400/40 hover:text-red-400 disabled:opacity-40"
          >
            Unpublish
          </button>
        {:else}
          <button
            type="button"
            onclick={publish}
            disabled={publishBusy || steps.length === 0}
            class="rounded-lg border border-accent/40 bg-accent/10 px-3 py-1.5 text-xs font-medium text-accent hover:bg-accent/20 disabled:opacity-40"
            title="Create a real Subsonic playlist so Symfonium can play it"
          >
            {publishBusy ? 'Publishing…' : 'Publish to Subsonic'}
          </button>
        {/if}
        <button
          type="button"
          onclick={playAll}
          disabled={steps.length === 0}
          class="rounded-lg bg-accent/15 px-3 py-1.5 text-xs font-medium text-accent hover:bg-accent/25 disabled:opacity-40"
        >
          Play all
        </button>
        <button
          type="button"
          onclick={save}
          disabled={saving || !dirty}
          class="rounded-lg border border-line px-3 py-1.5 text-xs text-ink-dim hover:border-accent/40 hover:text-accent disabled:opacity-40"
        >
          {saving ? 'Saving…' : 'Save'}
        </button>
      </div>
    </header>

    {#if publishMsg}
      <p class="mb-3 text-xs text-ink-dim">{publishMsg}</p>
    {/if}

    <section class="mb-6 grid grid-cols-1 gap-4 rounded-xl border border-line bg-surface-1/50 p-4 sm:grid-cols-2">
      <label class="block sm:col-span-2">
        <span class="mb-1 block text-xs text-ink-dim">Name</span>
        <input
          bind:value={name}
          oninput={() => (dirty = true)}
          class="w-full rounded-lg border border-line bg-surface-0 px-3 py-1.5 text-sm text-ink outline-none focus:border-accent/60"
        />
      </label>

      <label class="block sm:col-span-2">
        <span class="mb-1 flex items-center justify-between text-xs text-ink-dim">
          <span>Diversity</span>
          <span class="font-mono text-ink-faint">{Math.round(diversity * 100)}%</span>
        </span>
        <input
          type="range"
          min="0"
          max="1"
          step="0.05"
          value={diversity}
          oninput={(e) => {
            diversity = Number((e.currentTarget as HTMLInputElement).value)
            dirty = true
          }}
          class="w-full"
        />
        <span class="mt-1 block text-[11px] text-ink-faint">
          0% stays on the seed; 100% explores.
        </span>
      </label>

      <div class="grid grid-cols-2 gap-3">
        <label class="block">
          <span class="mb-1 block text-xs text-ink-dim">Energy min</span>
          <input
            type="number" min="0" max="1" step="0.05" value={energyMin ?? ''}
            oninput={(e) => { energyMin = num(e); dirty = true }}
            class="w-full rounded-lg border border-line bg-surface-0 px-2 py-1.5 text-sm text-ink outline-none focus:border-accent/60"
          />
        </label>
        <label class="block">
          <span class="mb-1 block text-xs text-ink-dim">Energy max</span>
          <input
            type="number" min="0" max="1" step="0.05" value={energyMax ?? ''}
            oninput={(e) => { energyMax = num(e); dirty = true }}
            class="w-full rounded-lg border border-line bg-surface-0 px-2 py-1.5 text-sm text-ink outline-none focus:border-accent/60"
          />
        </label>
      </div>

      <label class="block sm:col-span-2">
        <span class="mb-1 block text-xs text-ink-dim">Playlist refresh</span>
        <select
          class="w-full rounded-lg border border-line bg-surface-0 px-2 py-1.5 text-sm text-ink outline-none focus:border-accent/60"
          value={String(mix.refreshIntervalMins)}
          onchange={(e) => {
            mix = { ...mix!, refreshIntervalMins: Number((e.currentTarget as HTMLSelectElement).value) }
            dirty = true
          }}
        >
          <option value="0">Manual only</option>
          <option value="60">Every hour</option>
          <option value="360">Every 6 hours</option>
          <option value="1440">Every day</option>
        </select>
      </label>

      <div class="grid grid-cols-2 gap-3">
        <label class="block">
          <span class="mb-1 block text-xs text-ink-dim">BPM min</span>
          <input
            type="number" min="0" max="300" step="1" value={bpmMin ?? ''}
            oninput={(e) => { bpmMin = num(e); dirty = true }}
            class="w-full rounded-lg border border-line bg-surface-0 px-2 py-1.5 text-sm text-ink outline-none focus:border-accent/60"
          />
        </label>
        <label class="block">
          <span class="mb-1 block text-xs text-ink-dim">BPM max</span>
          <input
            type="number" min="0" max="300" step="1" value={bpmMax ?? ''}
            oninput={(e) => { bpmMax = num(e); dirty = true }}
            class="w-full rounded-lg border border-line bg-surface-0 px-2 py-1.5 text-sm text-ink outline-none focus:border-accent/60"
          />
        </label>
      </div>
    </section>

    <TrackTable tracks={steps.map((s) => s.track)} {steps} />
  {/if}
</div>
