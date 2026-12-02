<script lang="ts">
  import { onMount } from 'svelte'
  import { setPageTitle } from '../lib/title.svelte'
  import {
    api,
    subsonic,
    type Album,
    type Recommendation,
    type Track,
    type VibeResponse,
  } from '../lib/api'
  import { player } from '../lib/player.svelte'
  import { followLink, router } from '../lib/router.svelte'
  import { toast } from '../lib/toast.svelte'
  import Cover from '../components/Cover.svelte'
  import Skeleton from '../components/Skeleton.svelte'
  import TrackList from '../components/TrackList.svelte'

  let prompt = $state('')
  let busy = $state(false)
  let saving = $state(false)
  let result = $state<VibeResponse | null>(null)
  let error = $state<string | null>(null)

  let recommendations = $state<Recommendation[]>([])
  let recent = $state<Track[]>([])
  let fresh = $state<Album[]>([])
  let loading = $state(true)
  let loadError = $state<string | null>(null)

  const chips = [
    'chill',
    'energetic',
    'slow',
    'driving',
    'more variety',
    'instrumental',
  ]

  onMount(() => {
    setPageTitle('Vibe Home')
    void loadHome()
  })

  async function loadHome() {
    loading = true
    loadError = null
    try {
      const [recs, history, albums] = await Promise.allSettled([
        api.recommendations(),
        api.history(40),
        subsonic.albumList('newest', 8),
      ])
      if (recs.status === 'fulfilled') recommendations = recs.value.recommendations
      if (history.status === 'fulfilled') {
        const seen = new Set<string>()
        const tracks: Track[] = []
        for (const event of history.value.events) {
          if (seen.has(event.trackId)) continue
          seen.add(event.trackId)
          tracks.push({
            id: event.trackId,
            title: event.title,
            artist: event.artist,
            album: event.album,
            trackNumber: 0,
            discNumber: 1,
            durationMs: event.durationMs,
            bitrate: 0,
            sampleRate: 0,
            channels: 0,
            filePath: '',
            playCount: 0,
            rating: 0,
            createdAt: event.startedAt,
            analysed: false,
          })
          if (tracks.length >= 8) break
        }
        recent = tracks
      }
      if (albums.status === 'fulfilled') fresh = albums.value
      if (recs.status === 'rejected' && history.status === 'rejected') {
        loadError = 'Could not load your home shelves.'
      }
    } finally {
      loading = false
    }
  }

  async function refreshRecs() {
    try {
      await api.refreshRecommendations()
      recommendations = (await api.recommendations()).recommendations
      toast.success('Recommendations refreshed')
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'could not refresh')
    }
  }

  async function run() {
    const text = prompt.trim()
    if (!text || busy) return
    busy = true
    error = null
    try {
      result = await api.vibe(text, 25)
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
    player.setQueue(result.tracks.map((step) => step.track), 0)
  }

  async function saveAsMix() {
    if (!result || !prompt.trim()) return
    saving = true
    error = null
    try {
      const { mix } = await api.createMix({
        name: prompt.trim().slice(0, 80),
        promptText: prompt.trim(),
        seedArtistIds: result.seedArtistIds,
        diversityFactor: result.diversity,
      })
      toast.success('Saved as a smart mix')
      router.go(`/mixes/${mix.id}`)
    } catch (err) {
      error = err instanceof Error ? err.message : 'could not save the mix'
    } finally {
      saving = false
    }
  }
</script>

<div class="mx-auto w-full max-w-6xl px-4 py-6 sm:px-6">
  <header class="mb-6">
    <h1 id="page-title" tabindex="-1" class="text-xl font-semibold tracking-tight text-ink outline-none sm:text-2xl">
      What are we listening to?
    </h1>
    <p class="mt-1 text-sm text-ink-dim">
      Describe a mood, name artists, or set a tempo. Soncore builds the sequence and shows its work.
      Press <kbd class="rounded border border-line bg-surface-2 px-1 font-mono text-[10px]">/</kbd> to search.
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
      <label class="min-w-0 flex-1">
        <span class="sr-only">Describe the mix you want</span>
        <input
          bind:value={prompt}
          placeholder="e.g. ethereal forest folk, late-night Cure, 120-128 bpm"
          class="w-full bg-transparent px-2 py-2 text-sm text-ink placeholder:text-ink-faint focus:outline-none"
        />
      </label>
      <button
        type="submit"
        disabled={busy || !prompt.trim()}
        class="shrink-0 rounded-lg bg-accent px-3 py-2 text-sm font-medium text-surface-0 disabled:opacity-40"
      >
        {busy ? 'Building…' : 'Build'}
      </button>
    </div>

    <div class="mt-2 flex flex-wrap gap-1.5 border-t border-line/60 px-1 pt-2.5">
      {#each chips as chip (chip)}
        <button
          type="button"
          onclick={() => addChip(chip)}
          class="rounded-full border border-line px-2.5 py-1 text-[11px] text-ink-dim hover:border-accent/40 hover:text-accent"
        >
          {chip}
        </button>
      {/each}
    </div>
  </form>

  {#if error}
    <p class="mt-3 text-xs text-red-300" role="alert">{error}</p>
  {/if}

  {#if result}
    <section class="mt-8" aria-labelledby="preview-heading">
      <div class="mb-3 flex flex-wrap items-center gap-2">
        <h2 id="preview-heading" class="text-sm font-medium text-ink">Preview</h2>
        <span class="rounded border border-line px-1.5 py-0.5 font-mono text-[10px] uppercase tracking-wider text-ink-faint">
          {result.space}
        </span>
        {#each result.applied as rule (rule)}
          <span class="rounded-full bg-accent/10 px-2 py-0.5 text-[11px] text-accent">{rule}</span>
        {/each}
        {#if result.unmatched}
          <span class="rounded-full bg-amber-500/10 px-2 py-0.5 text-[11px] text-amber-300">
            No clear signals — try chips or an artist name
          </span>
        {/if}

        <span class="ml-auto flex gap-2">
          <button
            type="button"
            onclick={playResult}
            disabled={result.tracks.length === 0}
            class="rounded-lg bg-accent/15 px-3 py-1.5 text-xs font-medium text-accent hover:bg-accent/25 disabled:opacity-40"
          >Play all</button>
          <button
            type="button"
            onclick={saveAsMix}
            disabled={saving || result.tracks.length === 0}
            class="rounded-lg border border-line px-3 py-1.5 text-xs text-ink-dim hover:border-accent/40 hover:text-accent disabled:opacity-40"
          >{saving ? 'Saving…' : 'Save as mix'}</button>
          <button
            type="button"
            onclick={() => (result = null)}
            class="rounded-lg px-2 py-1.5 text-xs text-ink-faint hover:text-ink"
          >Close</button>
        </span>
      </div>

      <TrackList tracks={result.tracks.map((step) => step.track)} steps={result.tracks} />
    </section>
  {/if}

  {#if loading}
    <div class="mt-8 space-y-3">
      <div class="h-4 w-24 animate-pulse rounded bg-surface-2"></div>
      <Skeleton rows={4} />
    </div>
  {:else}
    {#if loadError}
      <div class="mt-6 rounded-xl border border-red-500/30 bg-red-950/20 px-4 py-3 text-sm text-red-200">
        {loadError}
        <button type="button" onclick={() => void loadHome()} class="ml-2 text-xs underline">Retry</button>
      </div>
    {/if}

    {#if recommendations.length > 0}
      <section class="mt-10" aria-labelledby="foryou-heading">
        <div class="mb-3 flex items-baseline justify-between">
          <h2 id="foryou-heading" class="text-sm font-medium text-ink">For You</h2>
          <button
            type="button"
            onclick={refreshRecs}
            class="text-[11px] text-ink-faint hover:text-accent"
          >Refresh</button>
        </div>
        <div class="grid grid-cols-2 gap-2 sm:grid-cols-3 lg:grid-cols-4">
          {#each recommendations as rec (rec.id)}
            <a
              href="/playlists/{rec.playlistId}"
              onclick={(e) => followLink(e, `/playlists/${rec.playlistId}`)}
              class="group flex flex-col overflow-hidden rounded-xl border border-line bg-surface-1/50 text-left hover:border-accent/30 hover:bg-surface-2/60"
            >
              <span class="aspect-square w-full overflow-hidden">
                <Cover id={rec.coverArt} size={400} rounded="rounded-none" />
              </span>
              <span class="flex flex-col gap-1 p-3">
                <span class="truncate text-sm text-ink group-hover:text-accent">{rec.name}</span>
                {#if rec.reason}
                  <span class="line-clamp-2 text-[11px] leading-snug text-ink-dim">{rec.reason}</span>
                {/if}
                <span class="text-[11px] text-ink-dim">{rec.trackCount} tracks</span>
              </span>
            </a>
          {/each}
        </div>
      </section>
    {/if}

    {#if recent.length > 0}
      <section class="mt-10" aria-labelledby="recent-heading">
        <div class="mb-3 flex items-baseline justify-between">
          <h2 id="recent-heading" class="text-sm font-medium text-ink">Jump back in</h2>
          <a href="/stats" onclick={(e) => followLink(e, '/stats')} class="text-[11px] text-ink-faint hover:text-accent">
            History →
          </a>
        </div>
        <div class="grid grid-cols-2 gap-2 sm:grid-cols-4">
          {#each recent as track (track.id)}
            <button
              type="button"
              onclick={() => player.playTrack(track, recent)}
              class="group flex flex-col gap-2 rounded-xl border border-line bg-surface-1/50 p-2.5 text-left hover:border-accent/30 hover:bg-surface-2/60"
            >
              <span class="block truncate text-xs text-ink group-hover:text-accent">{track.title}</span>
              <span class="block truncate text-[11px] text-ink-dim">{track.artist}</span>
            </button>
          {/each}
        </div>
      </section>
    {/if}

    {#if fresh.length > 0}
      <section class="mt-10" aria-labelledby="fresh-heading">
        <div class="mb-3 flex items-baseline justify-between">
          <h2 id="fresh-heading" class="text-sm font-medium text-ink">Recently added</h2>
          <a href="/library?tab=albums" onclick={(e) => followLink(e, '/library?tab=albums')} class="text-[11px] text-ink-faint hover:text-accent">
            Library →
          </a>
        </div>
        <div class="grid grid-cols-2 gap-3 sm:grid-cols-4">
          {#each fresh as album (album.id)}
            <a
              href="/albums/{album.id}"
              onclick={(e) => followLink(e, `/albums/${album.id}`)}
              class="group rounded-xl border border-line bg-surface-1/50 p-2 hover:border-accent/30"
            >
              <span class="mb-2 block aspect-square overflow-hidden rounded-lg bg-surface-2">
                <Cover id={album.coverArt} size={300} />
              </span>
              <span class="block truncate text-xs text-ink group-hover:text-accent">{album.name}</span>
              <span class="block truncate text-[11px] text-ink-dim">{album.artist}</span>
            </a>
          {/each}
        </div>
      </section>
    {/if}
  {/if}
</div>
