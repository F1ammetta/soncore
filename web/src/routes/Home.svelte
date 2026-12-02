<script lang="ts">
  import { onMount } from 'svelte'
  import { setPageTitle } from '../lib/title.svelte'
  import {
    api,
    coverUrl,
    subsonic,
    type Album,
    type PlaybackEvent,
    type Recommendation,
    type ScanStatus,
    type Track,
    type VibeResponse,
  } from '../lib/api'
  import { applyAmbient } from '../lib/ambient'
  import { fmtMs } from '../lib/format'
  import { cached, clearVibe, homeCache, vibeState } from '../lib/home.svelte'
  import { isFinished, KIND_LABELS, playbackProgress, recommendationLabel, signalLabel } from '../lib/home'
  import { player } from '../lib/player.svelte'
  import { followLink, router } from '../lib/router.svelte'
  import { toast } from '../lib/toast.svelte'
  import MediaCard from '../components/MediaCard.svelte'
  import Shelf from '../components/Shelf.svelte'
  import TrackList from '../components/TrackList.svelte'
  import type { Snippet } from 'svelte'

  type Loadable<T> = { loading: boolean; error: string | null; data: T }

  let recs = $state<Loadable<Recommendation[]>>({ loading: true, error: null, data: [] })
  let recent = $state<Loadable<PlaybackEvent[]>>({ loading: true, error: null, data: [] })
  let fresh = $state<Loadable<Album[]>>({ loading: true, error: null, data: [] })
  let scan = $state<ScanStatus | null>(null)

  let prompt = $state(vibeState.prompt)
  let busy = $state(false)
  let saving = $state(false)
  let error = $state<string | null>(null)
  let announcing = $state('')
  let showAllTracks = $state(false)

  const result = $derived(vibeState.result)
  const chips = [
    { label: 'chill', token: 'chill' },
    { label: 'focus', token: 'focus' },
    { label: 'late night', token: 'late night' },
    { label: 'instrumental', token: 'instrumental' },
    { label: 'driving', token: 'driving' },
    { label: 'dreamy', token: 'dreamy' },
  ]

  const greeting = $derived.by(() => {
    const hour = new Date().getHours()
    if (hour < 5) return 'Still up?'
    if (hour < 12) return 'Good morning'
    if (hour < 18) return 'Good afternoon'
    return 'Good evening'
  })

  // The most recent listen that was not finished: that is what "continue" means.
  const continueEvent = $derived(
    recent.data.find((e) => e.playedMs > 0 && e.completion < 0.95) ?? null,
  )
  const resumeShelf = $derived(
    recent.data.filter((e) => e.trackId !== continueEvent?.trackId).slice(0, 4),
  )

  const status = $derived.by(() => {
    if (!scan) return null
    if (scan.scanning) return { label: `Scanning · ${scan.count.toLocaleString()} files`, href: '/stats' }
    const total = scan.count || 0
    const analysed = scan.analysed ?? 0
    if (total > 0 && analysed < total) {
      return {
        label: `Analysing ${Math.round((analysed / total) * 100)}% · ${analysed.toLocaleString()}/${total.toLocaleString()}`,
        href: '/stats',
      }
    }
    return null
  })

  const activeChips = $derived(
    chips.filter((c) => prompt.toLowerCase().includes(c.token)).map((c) => c.token),
  )

  const previewDuration = $derived(
    (result?.tracks ?? []).reduce((n, step) => n + step.track.durationMs, 0),
  )
  const previewTracks = $derived((result?.tracks ?? []).map((step) => step.track))
  const visibleTracks = $derived(showAllTracks ? previewTracks : previewTracks.slice(0, 8))
  const signals = $derived(dedupe((result?.applied ?? []).map(signalLabel)))

  onMount(() => {
    setPageTitle('Vibe Home')

    // Reuse the shelves when the user comes back within a minute.
    const cachedRecs = cached(homeCache.recs)
    if (cachedRecs) recs = { loading: false, error: null, data: cachedRecs }
    else void loadRecs()

    const cachedRecent = cached(homeCache.recent)
    if (cachedRecent) recent = { loading: false, error: null, data: cachedRecent }
    else void loadHistory()

    const cachedFresh = cached(homeCache.fresh)
    if (cachedFresh) fresh = { loading: false, error: null, data: cachedFresh }
    else void loadFresh()

    void loadScan()

    // A shared/bookmarked prompt rebuilds the preview.
    const fromUrl = router.query.get('q')
    if (fromUrl && !vibeState.result) {
      prompt = fromUrl
      void run()
    }
  })

  async function loadRecs() {
    recs = { ...recs, loading: true, error: null }
    try {
      const data = (await api.recommendations(true)).recommendations
      homeCache.recs = { at: Date.now(), data }
      recs = { loading: false, error: null, data }
    } catch (err) {
      recs = { ...recs, loading: false, error: err instanceof Error ? err.message : 'could not load recommendations' }
    }
  }

  async function loadHistory() {
    recent = { ...recent, loading: true, error: null }
    try {
      const res = await api.history(40)
      homeCache.recent = { at: Date.now(), data: res.events }
      recent = { loading: false, error: null, data: res.events }
      if (!player.current && continueEvent?.albumId) {
        void applyAmbient(coverUrl(continueEvent.albumId, 160))
      }
    } catch (err) {
      recent = { ...recent, loading: false, error: err instanceof Error ? err.message : 'could not load your history' }
    }
  }

  async function loadFresh() {
    fresh = { ...fresh, loading: true, error: null }
    try {
      const data = await subsonic.albumList('newest', 6)
      homeCache.fresh = { at: Date.now(), data }
      fresh = { loading: false, error: null, data }
    } catch (err) {
      fresh = { ...fresh, loading: false, error: err instanceof Error ? err.message : 'could not load new albums' }
    }
  }

  async function loadScan() {
    try {
      scan = await api.scan()
    } catch {
      /* status is a nicety */
    }
  }

  function toggleChip(token: string) {
    const lower = prompt.toLowerCase()
    if (lower.includes(token)) {
      const next = prompt.replace(new RegExp(`\\s*,?\\s*${token}`, 'i'), '').replace(/^\s*,\s*/, '')
      prompt = next.trim()
    } else {
      prompt = prompt.trim() ? `${prompt.trim()}, ${token}` : token
    }
  }

  async function refreshRecs() {
    recs = { ...recs, loading: true, error: null }
    try {
      await api.refreshRecommendations()
      await loadRecs()
      toast.success('Recommendations refreshed')
    } catch (err) {
      recs = { ...recs, loading: false, error: err instanceof Error ? err.message : 'refresh failed' }
    }
  }

  function surprise() {
    const seeds = [
      'ethereal folk for a rainy afternoon',
      'late-night synth pop, neon and rain',
      'warm jazz for cooking',
      'high-energy hip-hop for the gym',
      'slow ambient to fall asleep to',
      '90s guitar music, nostalgia',
    ]
    prompt = seeds[Math.floor(Math.random() * seeds.length)]
    void run()
  }

  async function run() {
    const text = prompt.trim()
    if (busy) return
    if (!text) {
      document.getElementById('vibe-prompt')?.focus()
      toast.push('Describe a mood or name an artist first.')
      return
    }
    busy = true
    error = null
    try {
      const built = await api.vibe(text, 25)
      vibeState.prompt = text
      vibeState.result = built
      vibeState.builtAt = Date.now()
      showAllTracks = false
      announcing = `Mix ready: ${built.tracks.length} tracks`
      window.history.replaceState({}, '', `/?q=${encodeURIComponent(text)}`)
      requestAnimationFrame(() => document.getElementById('preview-heading')?.focus({ preventScroll: true }))
    } catch (err) {
      error = err instanceof Error ? err.message : 'could not build a mix'
    } finally {
      busy = false
    }
  }

  function closePreview() {
    clearVibe()
    showAllTracks = false
    window.history.replaceState({}, '', '/')
  }

  function playResult() {
    if (!result || result.tracks.length === 0) return
    player.setQueue(result.tracks.map((step) => step.track), 0)
  }

  async function saveAsMix() {
    if (!result || !result.prompt.trim()) return
    saving = true
    error = null
    try {
      const { mix } = await api.createMix({
        name: result.prompt.trim().slice(0, 80),
        promptText: result.prompt,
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

  async function playRec(rec: Recommendation) {
    try {
      const playlist = await subsonic.playlist(rec.playlistId)
      if (playlist.entries.length === 0) {
        toast.error('That playlist is empty.')
        return
      }
      player.setQueue(playlist.entries, 0)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'could not open the playlist')
    }
  }

  async function playAlbum(album: Album) {
    try {
      const res = await subsonic.album(album.id)
      if (res.album.songs.length === 0) {
        toast.error('That album has no tracks.')
        return
      }
      player.setQueue(res.album.songs, 0)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'could not open the album')
    }
  }

  async function resume(event: PlaybackEvent) {
    try {
      const track = await subsonic.song(event.trackId)
      const finished = event.completion >= 0.95
      if (finished) player.playTrack(track)
      else player.playResume(track, event.playedMs)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'could not load the track')
    }
  }

  function dedupe(values: string[]): string[] {
    return [...new Set(values)]
  }

  const progressOf = playbackProgress
</script>

<div class="mx-auto w-full max-w-6xl px-4 py-6 sm:px-6">
  <header class="mb-4 flex flex-wrap items-center justify-between gap-2">
    <p class="text-sm text-ink-dim">{greeting}</p>
    {#if status}
      <a
        href={status.href}
        onclick={(e) => followLink(e, status!.href)}
        class="inline-flex items-center gap-1.5 rounded-full border border-line bg-surface-1/60 px-2.5 py-1 text-[11px] text-ink-dim hover:border-accent/40 hover:text-accent"
      >
        <span class="h-1.5 w-1.5 rounded-full {scan?.scanning ? 'animate-pulse bg-accent' : 'bg-amber-400'}"></span>
        {status.label}
      </a>
    {/if}
  </header>

  <section class="ambient-glow relative overflow-hidden rounded-2xl border border-line bg-surface-1/40 p-4 sm:p-6" aria-label="Build a mix">
    <div class="relative grid gap-6 lg:grid-cols-[minmax(0,1fr)_19rem]">
      <div class="min-w-0">
        <h1 id="page-title" tabindex="-1" class="text-3xl font-semibold tracking-tight text-ink outline-none sm:text-4xl">
          What do you want to hear?
        </h1>
        <p class="mt-2 max-w-xl text-sm text-ink-dim">
          Describe a mood or name artists. Soncore builds the sequence and shows its work.
        </p>

        <form
          onsubmit={(e) => {
            e.preventDefault()
            void run()
          }}
          class="mt-5"
          aria-busy={busy}
        >
          <label class="block">
            <span class="sr-only">Describe the mix you want</span>
            <input
              id="vibe-prompt"
              bind:value={prompt}
              type="text"
              enterkeyhint="go"
              autocomplete="off"
              placeholder="e.g. ethereal forest folk, late-night Cure, Ado"
              class="w-full rounded-xl border border-line bg-surface-0/80 px-4 py-3 text-base text-ink placeholder:text-ink-dim focus:border-accent focus:outline-none focus:ring-2 focus:ring-accent/30"
            />
          </label>

          <div class="mt-3 flex flex-wrap items-center gap-2">
            <button
              type="submit"
              disabled={busy}
              class="rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface-0 transition-opacity hover:opacity-90 disabled:opacity-40"
            >
              {busy ? 'Building…' : 'Build mix'}
            </button>
            <button
              type="button"
              onclick={surprise}
              disabled={busy}
              class="rounded-lg border border-line bg-surface-1/60 px-3 py-2 text-sm text-ink-dim hover:border-accent/40 hover:text-accent disabled:opacity-40"
            >
              Surprise me
            </button>
            {#if busy}<span class="text-xs text-ink-dim">Building…</span>{/if}
          </div>
        </form>

        <div class="mt-3 flex flex-wrap gap-1.5" role="group" aria-label="Mood shortcuts">
          {#each chips as chip (chip.token)}
            {@const active = activeChips.includes(chip.token)}
            <button
              type="button"
              aria-pressed={active}
              onclick={() => toggleChip(chip.token)}
              class="rounded-full border px-3 py-1 text-xs transition-colors
                {active
                ? 'border-accent/50 bg-accent/15 text-accent'
                : 'border-line text-ink-dim hover:border-accent/40 hover:text-accent'}"
            >
              {chip.label}
            </button>
          {/each}
        </div>
      </div>

      <!-- Continue listening -->
      <div>
        {#if continueEvent}
          <div class="rounded-xl border border-line bg-surface-0/70 p-2.5">
            <p class="mb-2 px-1 text-[11px] font-medium uppercase tracking-wider text-ink-dim">Continue listening</p>
            <a
              href="/tracks/{continueEvent.trackId}"
              onclick={(e) => followLink(e, `/tracks/${continueEvent.trackId}`)}
              class="block rounded-lg focus-visible:outline-2 focus-visible:outline-accent"
            >
              <div class="flex items-center gap-3">
                <span class="h-16 w-16 shrink-0 overflow-hidden rounded-lg ring-1 ring-line">
                  {#if continueEvent.albumId}
                    <img src={coverUrl(continueEvent.albumId, 160) ?? ''} alt="" class="h-full w-full object-cover" loading="lazy" />
                  {:else}
                    <span class="grid h-full w-full place-items-center bg-surface-2 text-ink-dim">♪</span>
                  {/if}
                </span>
                <span class="min-w-0">
                  <span class="block truncate text-sm text-ink">{continueEvent.title}</span>
                  <span class="block truncate text-xs text-ink-dim">{continueEvent.artist}</span>
                  <span class="mt-1 block text-[11px] text-ink-dim">
                    {Math.round(progressOf(continueEvent) * 100)}% · {fmtMs(Math.max(0, continueEvent.durationMs - continueEvent.playedMs))} left
                  </span>
                </span>
              </div>
              <div class="mt-2 h-1 overflow-hidden rounded-full bg-surface-2">
                <div class="h-full rounded-full bg-accent/80" style="width: {Math.round(progressOf(continueEvent) * 100)}%"></div>
              </div>
            </a>
            <button
              type="button"
              onclick={() => continueEvent && resume(continueEvent)}
              class="mt-2 w-full rounded-lg bg-accent/15 px-3 py-2 text-xs font-medium text-accent hover:bg-accent/25"
            >
              Resume {fmtMs(continueEvent.playedMs)}
            </button>
          </div>
        {:else}
          <div class="flex h-full min-h-32 items-center justify-center rounded-xl border border-dashed border-line bg-surface-0/40 p-4 text-center text-xs text-ink-dim">
            Play something and it will show up here, ready to resume.
          </div>
        {/if}
      </div>
    </div>
  </section>

  {#if error}
    <p class="mt-3 text-xs text-red-300" role="alert">{error}</p>
  {/if}
  <p class="sr-only" aria-live="polite">{announcing}</p>

  {#if result}
    <section class="mt-8 rounded-2xl border border-line bg-surface-1/40 p-4 sm:p-5" aria-labelledby="preview-heading">
      <div class="flex flex-wrap items-start justify-between gap-3">
        <div class="min-w-0">
          <h2 id="preview-heading" tabindex="-1" class="text-lg font-medium tracking-tight text-ink outline-none">Preview</h2>
          <p class="mt-1 text-sm text-ink-dim">
            “{result.prompt}” · {result.tracks.length} tracks · {fmtMs(previewDuration)}
          </p>
          {#if signals.length > 0}
            <div class="mt-2 flex flex-wrap gap-1.5">
              {#each signals as signal (signal)}
                <span class="rounded-full bg-accent/10 px-2 py-0.5 text-[11px] text-accent">{signal}</span>
              {/each}
            </div>
          {/if}
          {#if result.unmatched}
            <p class="mt-2 text-[11px] text-amber-300">
              No clear signals in that prompt — add a genre, an artist, or use a chip.
            </p>
          {/if}
        </div>
        <div class="flex flex-wrap gap-2">
          <button
            type="button"
            onclick={playResult}
            disabled={result.tracks.length === 0}
            class="rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface-0 disabled:opacity-40"
          >
            Play mix
          </button>
          <button
            type="button"
            onclick={saveAsMix}
            disabled={saving || !result.prompt.trim()}
            class="rounded-lg border border-line px-3 py-2 text-sm text-ink-dim hover:border-accent/40 hover:text-accent disabled:opacity-40"
          >
            {saving ? 'Saving…' : 'Save as mix'}
          </button>
          <button type="button" onclick={closePreview} class="rounded-lg px-2 py-2 text-sm text-ink-dim hover:text-ink">
            Close
          </button>
        </div>
      </div>

      <div class="mt-4">
        <TrackList tracks={visibleTracks} />
      </div>
      {#if previewTracks.length > 8}
        <button
          type="button"
          onclick={() => (showAllTracks = !showAllTracks)}
          class="mt-3 w-full rounded-lg border border-line px-3 py-2 text-xs text-ink-dim hover:border-accent/40 hover:text-accent"
        >
          {showAllTracks ? 'Show fewer' : `Show all ${previewTracks.length} tracks`}
        </button>
      {/if}
    </section>
  {/if}

  <Shelf
    title="For You"
    subtitle="Self-maintaining playlists, ordered by how personal they are"
    loading={recs.loading}
    error={recs.error}
    onretry={loadRecs}
    cards={6}
  >
    {#snippet action()}
      <div class="flex items-center gap-3">
        {#if recs.data.length > 0}
          <button
            type="button"
            onclick={refreshRecs}
            disabled={recs.loading}
            class="text-xs text-ink-dim hover:text-accent disabled:opacity-40"
          >
            {recs.loading ? 'Refreshing…' : 'Refresh'}
          </button>
        {/if}
        <a href="/playlists" onclick={(e) => followLink(e, '/playlists')} class="text-xs text-ink-dim hover:text-accent">
          See all →
        </a>
      </div>
    {/snippet}

    {#if recs.data.length > 0}
      <div class="grid grid-cols-2 gap-4 sm:grid-cols-3 lg:grid-cols-6">
        {#each recs.data.slice(0, 6) as rec (rec.id)}
          {@const label = recommendationLabel(rec)}
          <MediaCard
            href={`/playlists/${rec.playlistId}`}
            coverId={rec.coverArt}
            title={label.title}
            subtitle={label.subtitle}
            meta={`${rec.trackCount} tracks · ${fmtMs(rec.durationMs ?? 0)}`}
            badge={KIND_LABELS[rec.kind]}
            onplay={() => playRec(rec)}
            playLabel="Play {label.title}"
            size={400}
          />
        {/each}
      </div>
    {:else}
      {@const analysed = scan?.analysed ?? 0}
      {@const total = scan?.count ?? 0}
      <div class="rounded-xl border border-dashed border-line px-6 py-8 text-center">
        {#if total > 0 && analysed < 8}
          <p class="text-sm text-ink-dim">Recommendations unlock once enough of your library is analysed.</p>
          <p class="mt-1 text-xs text-ink-dim">{analysed} of {total} tracks analysed so far.</p>
        {:else}
          <p class="text-sm text-ink-dim">No recommendations yet — generate them from your play history.</p>
        {/if}
        <div class="mt-3 flex justify-center gap-2">
          <button
            type="button"
            onclick={refreshRecs}
            disabled={recs.loading}
            class="rounded-lg bg-accent/15 px-3 py-1.5 text-xs text-accent hover:bg-accent/25 disabled:opacity-40"
          >
            {recs.loading ? 'Generating…' : 'Generate recommendations'}
          </button>
          <a href="/stats" onclick={(e) => followLink(e, '/stats')} class="rounded-lg border border-line px-3 py-1.5 text-xs text-ink-dim hover:text-ink">
            Analysis status
          </a>
        </div>
      </div>
    {/if}
  </Shelf>

  <Shelf
    title="Jump back in"
    subtitle="Pick up where you left off"
    loading={recent.loading}
    error={recent.error}
    onretry={loadHistory}
    wide
    cards={2}
    empty="Play something and your resumable listens appear here."
  >
    {#snippet action()}
      <a href="/stats" onclick={(e) => followLink(e, '/stats')} class="text-xs text-ink-dim hover:text-accent">
        History →
      </a>
    {/snippet}

    <div class="grid gap-3 sm:grid-cols-2">
      {#each resumeShelf as event (event.trackId + event.startedAt)}
        {@const finished = isFinished(event)}
        <MediaCard
          wide
          href={`/tracks/${event.trackId}`}
          coverId={event.albumId}
          title={event.title}
          subtitle={`${event.artist}${event.album ? ` · ${event.album}` : ''}`}
          meta={finished ? 'Finished' : `${fmtMs(event.playedMs)} in · ${fmtMs(Math.max(0, event.durationMs - event.playedMs))} left`}
          progress={finished ? undefined : progressOf(event)}
          onplay={() => resume(event)}
          playLabel={finished ? `Play ${event.title} again` : `Resume ${event.title}`}
          size={200}
        />
      {/each}
    </div>
  </Shelf>

  <Shelf
    title="Recently added"
    subtitle="Newest arrivals in the library"
    loading={fresh.loading}
    error={fresh.error}
    onretry={loadFresh}
    cards={6}
    empty="The library is empty — run a scan from Settings."
  >
    {#snippet action()}
      <a href="/library?tab=albums" onclick={(e) => followLink(e, '/library?tab=albums')} class="text-xs text-ink-dim hover:text-accent">
        Library →
      </a>
    {/snippet}

    <div class="grid grid-cols-2 gap-4 sm:grid-cols-3 lg:grid-cols-6">
      {#each fresh.data as album (album.id)}
        <MediaCard
          href={`/albums/${album.id}`}
          coverId={album.coverArt}
          title={album.name}
          subtitle={album.artist ?? ''}
          meta={album.year ? String(album.year) : ''}
          onplay={() => playAlbum(album)}
          playLabel="Play {album.name}"
          size={300}
        />
      {/each}
    </div>
  </Shelf>
</div>
