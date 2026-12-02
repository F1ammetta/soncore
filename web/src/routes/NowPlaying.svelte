<script lang="ts">
  import { onDestroy, onMount } from 'svelte'
  import { setPageTitle } from '../lib/title.svelte'
  import { api, subsonic, type LyricsDoc } from '../lib/api'
  import { fmtQuality, fmtTime, pct } from '../lib/format'
  import { activeLineIndex, formatOffset, seekSecondsForLine } from '../lib/lyrics'
  import { player } from '../lib/player.svelte'
  import { followLink, router } from '../lib/router.svelte'
  import { toast } from '../lib/toast.svelte'
  import Cover from '../components/Cover.svelte'
  import Telemetry from '../components/Telemetry.svelte'

  let doc = $state<LyricsDoc | null>(null)
  let status = $state<'idle' | 'loading' | 'ready' | 'none' | 'error'>('idle')
  let retrying = $state(false)
  let token = 0

  let starred = $state<Record<string, boolean>>({})
  let offsetMs = $state(0)
  let fontSize = $state<'sm' | 'md' | 'lg'>('md')
  let following = $state(true)
  let resumeTimer: ReturnType<typeof setTimeout> | null = null
  let lyricsBox = $state<HTMLElement | null>(null)
  let lineEls: HTMLElement[] = []

  const track = $derived(player.current)
  const nextTrack = $derived(
    player.index >= 0 ? (player.queue[player.index + 1] ?? null) : null,
  )
  const isStarred = $derived(track ? (starred[track.id] ?? !!track.starredAt) : false)
  const lines = $derived(doc?.lines ?? [])
  const synced = $derived(Boolean(doc?.synced && lines.length > 0))
  const reducedMotion = $derived(
    typeof window !== 'undefined' && window.matchMedia?.('(prefers-reduced-motion: reduce)').matches,
  )
  const buffering = $derived(
    player.playing && player.duration > 0 && player.buffered <= player.position + 0.5,
  )
  const fontSizeClass = $derived(fontSize === 'lg' ? 'text-lg sm:text-xl' : fontSize === 'sm' ? 'text-sm' : 'text-base sm:text-lg')

  const activeIndex = $derived(synced ? activeLineIndex(lines, player.position * 1000, offsetMs) : -1)
  const offsetLabel = $derived(formatOffset(offsetMs))

  const sourceLabel = (source: string | undefined) => {
    switch (source) {
      case 'embedded':
        return 'From the file'
      case 'sidecar':
        return 'Sidecar file'
      case 'lrclib':
        return 'LRCLIB'
      case 'netease':
        return 'NetEase'
      case 'qq':
        return 'QQ Music'
      default:
        return ''
    }
  }

  onMount(() => {
    const savedFont = localStorage.getItem('soncore.lyrics.size')
    if (savedFont === 'sm' || savedFont === 'md' || savedFont === 'lg') fontSize = savedFont
    requestAnimationFrame(() => document.getElementById('page-title')?.focus({ preventScroll: true }))
  })

  onDestroy(() => {
    if (resumeTimer) clearTimeout(resumeTimer)
  })

  // Fetch lyrics for the current track, resetting the per-track nudge.
  $effect(() => {
    const current = track
    const mine = ++token
    doc = null
    offsetMs = 0
    following = true
    if (!current) {
      status = 'idle'
      return
    }
    const saved = localStorage.getItem(`soncore.lyrics.offset.${current.id}`)
    if (saved && Number.isFinite(Number(saved))) offsetMs = Number(saved)
    status = 'loading'
    void (async () => {
      try {
        const res = await api.lyrics(current.id)
        if (mine !== token) return
        doc = res
        status = res.found ? 'ready' : 'none'
      } catch {
        if (mine === token) status = 'error'
      }
    })()
  })

  // Title reflects the track, not just the route.
  $effect(() => {
    const current = track
    if (current) setPageTitle(`${current.title}${current.artist ? ` — ${current.artist}` : ''}`)
    else setPageTitle('Now Playing')
  })

  // Auto-scroll only while the listener is following the song.
  $effect(() => {
    const idx = activeIndex
    if (!following || idx < 0) return
    scrollToActive()
    void idx
    void synced
  })

  $effect(() => {
    if (following) scrollToActive()
  })

  function scrollToActive() {
    const box = lyricsBox
    const el = lineEls[activeIndex]
    if (!box || !el) return
    const top = el.offsetTop - box.clientHeight / 2 + el.clientHeight / 2
    box.scrollTo({ top: Math.max(0, top), behavior: reducedMotion ? 'auto' : 'smooth' })
  }

  function markUserScroll() {
    following = false
    if (resumeTimer) clearTimeout(resumeTimer)
    resumeTimer = setTimeout(() => (following = true), 6000)
  }

  function jumpToCurrent() {
    following = true
    if (resumeTimer) clearTimeout(resumeTimer)
    scrollToActive()
  }

  function nudge(deltaMs: number) {
    if (!track) return
    offsetMs = Math.round((offsetMs + deltaMs) / 500) * 500
    localStorage.setItem(`soncore.lyrics.offset.${track.id}`, String(offsetMs))
  }

  function resetNudge() {
    if (!track) return
    offsetMs = 0
    localStorage.removeItem(`soncore.lyrics.offset.${track.id}`)
  }

  function setFontSize(value: 'sm' | 'md' | 'lg') {
    fontSize = value
    localStorage.setItem('soncore.lyrics.size', value)
  }

  async function retryLyrics() {
    if (!track || retrying) return
    retrying = true
    try {
      const res = await api.refreshLyrics(track.id)
      doc = res
      status = res.found ? 'ready' : 'none'
      toast.push(res.found ? 'Lyrics refreshed' : 'Still no lyrics for this track.')
    } catch (err) {
      status = 'error'
      toast.error(err instanceof Error ? err.message : 'could not refresh lyrics')
    } finally {
      retrying = false
    }
  }

  async function toggleStar() {
    if (!track) return
    const next = !isStarred
    starred = { ...starred, [track.id]: next }
    try {
      await subsonic.star(track.id, next)
    } catch {
      starred = { ...starred, [track.id]: !next }
      toast.error('Could not update the favourite')
    }
  }

  async function mixFromArtist() {
    if (!track?.artistId) return
    try {
      const { mix } = await api.createMix({
        name: `${track.artist ?? 'Artist'} mix`,
        seedArtistIds: [track.artistId],
        diversityFactor: 0.45,
      })
      toast.success('Created a mix from this artist')
      router.go(`/mixes/${mix.id}`)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'could not create the mix')
    }
  }

  function seekLine(line: { start: number; value: string }, index: number) {
    player.seek(seekSecondsForLine(line, offsetMs))
    void index
  }

  function onLineKey(e: KeyboardEvent, index: number) {
    const go = (target: number) => {
      const clamped = Math.max(0, Math.min(lines.length - 1, target))
      lineEls[clamped]?.focus()
    }
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      go(index + 1)
    } else if (e.key === 'ArrowUp') {
      e.preventDefault()
      go(index - 1)
    } else if (e.key === 'Home') {
      e.preventDefault()
      go(0)
    } else if (e.key === 'End') {
      e.preventDefault()
      go(lines.length - 1)
    }
  }

  // Scrubber: preview while dragging, commit on release (same model as the dock).
  let scrubbing = $state(false)
  let scrubValue = $state(0)
  const displayProgress = $derived(scrubbing ? scrubValue : player.progress)
  const bufferedRatio = $derived(player.duration > 0 ? player.buffered / player.duration : 0)

  function ratioFrom(e: PointerEvent): number {
    const rect = (e.currentTarget as HTMLElement).getBoundingClientRect()
    return Math.min(1, Math.max(0, (e.clientX - rect.left) / rect.width))
  }

  function onScrubDown(e: PointerEvent) {
    if (!track || player.duration <= 0) return
    scrubbing = true
    ;(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
    scrubValue = ratioFrom(e)
  }

  function onScrubMove(e: PointerEvent) {
    if (scrubbing) scrubValue = ratioFrom(e)
  }

  function onScrubUp(e: PointerEvent) {
    if (!scrubbing) return
    scrubbing = false
    player.seek(ratioFrom(e) * player.duration)
  }

  function onScrubKey(e: KeyboardEvent) {
    if (e.key === 'ArrowRight') {
      e.preventDefault()
      player.seek(player.position + 5)
    } else if (e.key === 'ArrowLeft') {
      e.preventDefault()
      player.seek(player.position - 5)
    } else if (e.key === 'Home') {
      e.preventDefault()
      player.seek(0)
    } else if (e.key === 'End') {
      e.preventDefault()
      player.seek(player.duration)
    }
  }
</script>

<div class="fixed inset-0 z-40 flex flex-col bg-surface-0">
  <div class="ambient-glow pointer-events-none absolute inset-0 opacity-50" aria-hidden="true"></div>

  <header class="relative flex items-center justify-between gap-2 px-3 pb-1 pt-[calc(0.75rem+env(safe-area-inset-top))] sm:px-6">
    <button
      type="button"
      onclick={() => router.back('/')}
      class="grid h-11 w-11 place-items-center rounded-full border border-line bg-surface-1/60 text-ink-dim hover:text-ink"
      aria-label="Back"
      title="Back"
    >
      <svg viewBox="0 0 24 24" class="h-5 w-5" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true"><path d="M15 6l-6 6 6 6" /></svg>
    </button>
    <p class="text-[11px] uppercase tracking-[0.2em] text-ink-dim">Now playing</p>
    <button
      type="button"
      onclick={() => (player.queueOpen = !player.queueOpen)}
      class="grid h-11 w-11 place-items-center rounded-full border border-line bg-surface-1/60 text-ink-dim hover:text-ink {player.queueOpen ? 'text-accent' : ''}"
      aria-label="Queue"
      aria-pressed={player.queueOpen}
      title="Queue"
    >
      <svg viewBox="0 0 24 24" class="h-5 w-5" fill="none" stroke="currentColor" stroke-width="1.8" aria-hidden="true"><path d="M4 7h16M4 12h16M4 17h9" /></svg>
    </button>
  </header>

  {#if !track}
    <div class="relative grid flex-1 place-items-center px-6 pb-[env(safe-area-inset-bottom)]">
      {#if player.restoring}
        <div class="w-full max-w-sm space-y-3" aria-busy="true">
          <div class="mx-auto h-40 w-40 animate-pulse rounded-xl bg-surface-2"></div>
          <div class="mx-auto h-3 w-40 animate-pulse rounded bg-surface-2"></div>
          <p class="text-center text-xs text-ink-dim">Restoring your queue…</p>
        </div>
      {:else}
        <div class="text-center">
          <p class="text-sm text-ink-dim">Nothing is playing.</p>
          <button
            type="button"
            onclick={() => router.go('/library')}
            class="mt-3 rounded-lg bg-accent/15 px-4 py-2 text-sm text-accent hover:bg-accent/25"
          >Browse the library</button>
        </div>
      {/if}
    </div>
  {:else}
    <div class="relative mx-auto grid w-full max-w-6xl flex-1 gap-6 overflow-y-auto px-4 pb-[calc(1rem+env(safe-area-inset-bottom))] pt-2 sm:px-6 md:min-h-0 md:grid-cols-[minmax(0,24rem)_minmax(0,1fr)] md:overflow-hidden">
      <!-- Left: artwork, identity, transport -->
      <section class="flex flex-col items-center gap-4 md:min-h-0 md:justify-center" aria-label="Player">
        <div class="h-[min(22rem,30vh)] w-[min(22rem,30vh,86vw)] shrink-0 overflow-hidden rounded-2xl shadow-2xl ring-1 ring-white/10">
          <Cover id={track.albumId} size={900} rounded="rounded-none" alt="{track.title} cover" />
        </div>

        <div class="w-full max-w-[24rem] text-center md:text-left">
          <h1
            id="page-title"
            tabindex="-1"
            class="truncate text-2xl font-semibold tracking-tight text-ink outline-none sm:text-3xl"
            title={track.title}
          >{track.title}</h1>
          <p class="truncate text-sm text-ink-dim" title={track.artist ?? ''}>
            {#if track.artistId}
              <a href="/artists/{track.artistId}" onclick={(e) => followLink(e, `/artists/${track.artistId}`)} class="hover:text-ink hover:underline">
                {track.artist ?? 'Unknown artist'}
              </a>
            {:else}
              {track.artist ?? 'Unknown artist'}
            {/if}
          </p>
          {#if track.album && track.albumId}
            <p class="mt-0.5 truncate text-xs text-ink-dim">
              Playing from
              <a href="/albums/{track.albumId}" onclick={(e) => followLink(e, `/albums/${track.albumId}`)} class="hover:text-ink hover:underline">
                {track.album}
              </a>
            </p>
          {/if}

          <div class="mt-2 flex flex-wrap items-center justify-center gap-2 md:justify-start">
            <span class="rounded border border-line bg-surface-1/60 px-1.5 py-0.5 font-mono text-[11px] text-ink-dim">{fmtQuality(track)}</span>
            <Telemetry {track} tone="bright" />
            {#if track.lufs}
              <span
                class="rounded border border-line px-1.5 py-0.5 font-mono text-[11px] text-ink-dim"
                title="Integrated loudness (EBU R128)">−{Math.abs(track.lufs).toFixed(1)} LUFS</span
              >
            {/if}
          </div>

          <div class="mt-3 flex flex-wrap items-center justify-center gap-1 md:justify-start">
            <button
              type="button"
              onclick={toggleStar}
              class="grid h-11 w-11 place-items-center rounded-full {isStarred ? 'text-accent' : 'text-ink-dim hover:bg-surface-2 hover:text-ink'}"
              aria-pressed={isStarred}
              aria-label={isStarred ? 'Remove from favourites' : 'Add to favourites'}
              title={isStarred ? 'Remove from favourites' : 'Add to favourites'}
            >
              <svg viewBox="0 0 24 24" class="h-5 w-5" fill={isStarred ? 'currentColor' : 'none'} stroke="currentColor" stroke-width="1.7" aria-hidden="true">
                <path d="M12 20s-7-4.4-7-9.2A4 4 0 0 1 12 8a4 4 0 0 1 7 2.8C19 15.6 12 20 12 20Z" />
              </svg>
            </button>
            {#if track.artistId}
              <button
                type="button"
                onclick={mixFromArtist}
                class="grid h-11 w-11 place-items-center rounded-full text-ink-dim hover:bg-surface-2 hover:text-ink"
                aria-label="Create a mix from {track.artist}"
                title="Mix from this artist"
              >
                <svg viewBox="0 0 24 24" class="h-5 w-5" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true">
                  <path d="M4 18h4V8H4zm6 0h4V4h-4zm6 0h4v-7h-4z" />
                </svg>
              </button>
            {/if}
            <a
              href="/tracks/{track.id}"
              onclick={(e) => followLink(e, `/tracks/${track.id}`)}
              class="grid h-11 w-11 place-items-center rounded-full text-ink-dim hover:bg-surface-2 hover:text-ink"
              aria-label="Open track analysis"
              title="Analysis"
            >
              <svg viewBox="0 0 24 24" class="h-5 w-5" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true"><path d="M4 20V10m5 10V4m5 16v-7m5 7V7" /></svg>
            </a>
            <button
              type="button"
              onclick={() => player.enqueue(track)}
              class="grid h-11 w-11 place-items-center rounded-full text-ink-dim hover:bg-surface-2 hover:text-ink"
              aria-label="Add this track to the queue"
              title="Add to queue"
            >
              <svg viewBox="0 0 24 24" class="h-5 w-5" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true"><path d="M12 5v14M5 12h14" /></svg>
            </button>
          </div>
        </div>

        <!-- Scrubber -->
        <div class="w-full max-w-[24rem]">
          <div class="flex items-center gap-2">
            <span class="w-10 text-right font-mono text-[11px] text-ink-dim tabular">{fmtTime(displayProgress * player.duration)}</span>
            <div
              class="group relative h-5 flex-1 cursor-pointer touch-none"
              role="slider"
              tabindex="0"
              aria-label="Seek"
              aria-valuemin="0"
              aria-valuemax={Math.round(player.duration)}
              aria-valuenow={Math.round(displayProgress * player.duration)}
              aria-valuetext="{fmtTime(displayProgress * player.duration)} of {fmtTime(player.duration)}"
              onpointerdown={onScrubDown}
              onpointermove={onScrubMove}
              onpointerup={onScrubUp}
              onkeydown={onScrubKey}
            >
              <div class="absolute inset-x-0 top-1/2 h-1.5 -translate-y-1/2 overflow-hidden rounded-full bg-white/10">
                <div class="absolute inset-y-0 left-0 rounded-full bg-white/20" style="width: {pct(bufferedRatio)}%"></div>
                <div class="absolute inset-y-0 left-0 rounded-full bg-accent" style="width: {pct(displayProgress)}%"></div>
              </div>
              <div
                class="absolute top-1/2 h-3.5 w-3.5 -translate-x-1/2 -translate-y-1/2 rounded-full bg-accent shadow opacity-0 transition-opacity group-hover:opacity-100 group-focus-visible:opacity-100"
                style="left: {pct(displayProgress)}%"
              ></div>
            </div>
            <span class="w-10 font-mono text-[11px] text-ink-dim tabular">{fmtTime(player.duration)}</span>
          </div>

          {#if player.error}
            <p class="mt-1 text-center text-[11px] text-red-300" role="alert">{player.error}</p>
          {:else if buffering}
            <p class="mt-1 text-center text-[11px] text-ink-dim" role="status">Buffering…</p>
          {/if}
        </div>

        <!-- Transport -->
        <div class="flex w-full max-w-[24rem] items-center justify-between gap-1">
          <button type="button" onclick={() => player.toggleShuffle()} class="grid h-11 w-11 place-items-center rounded-full {player.shuffle ? 'text-accent' : 'text-ink-dim hover:text-ink'}" aria-label="Shuffle" aria-pressed={player.shuffle}>
            <svg viewBox="0 0 24 24" class="h-5 w-5" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true"><path d="M16 4h4v4M20 4l-6 6M4 20l6-6M16 20h4v-4M20 20l-5-5M4 4l5 5" /></svg>
          </button>
          <button type="button" onclick={() => player.prev()} class="grid h-12 w-12 place-items-center rounded-full text-ink-dim hover:bg-surface-2 hover:text-ink" aria-label="Previous track">
            <svg viewBox="0 0 24 24" class="h-6 w-6" fill="currentColor" aria-hidden="true"><path d="M6 5h2v14H6zm3 7 9-7v14z" /></svg>
          </button>
          <button
            type="button"
            onclick={() => player.toggle()}
            class="grid h-14 w-14 place-items-center rounded-full bg-accent text-surface-0 shadow-[0_4px_20px_rgba(45,212,191,0.3)] transition-transform hover:scale-105"
            aria-label={player.playing ? 'Pause' : 'Play'}
          >
            {#if player.playing}
              <svg viewBox="0 0 24 24" class="h-6 w-6" fill="currentColor" aria-hidden="true"><path d="M7 5h4v14H7zM13 5h4v14h-4z" /></svg>
            {:else}
              <svg viewBox="0 0 24 24" class="ml-0.5 h-6 w-6" fill="currentColor" aria-hidden="true"><path d="M8 5v14l11-7z" /></svg>
            {/if}
          </button>
          <button type="button" onclick={() => player.next()} class="grid h-12 w-12 place-items-center rounded-full text-ink-dim hover:bg-surface-2 hover:text-ink" aria-label="Next track">
            <svg viewBox="0 0 24 24" class="h-6 w-6" fill="currentColor" aria-hidden="true"><path d="M16 5h2v14h-2zM6 5l9 7-9 7z" /></svg>
          </button>
          <button type="button" onclick={() => player.cycleRepeat()} class="grid h-11 w-11 place-items-center rounded-full {player.repeat === 'off' ? 'text-ink-dim hover:text-ink' : 'text-accent'}" aria-label="Repeat: {player.repeat}" aria-pressed={player.repeat !== 'off'}>
            <svg viewBox="0 0 24 24" class="h-5 w-5" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true">
              <path d="M17 2l3 3-3 3M4 12V9a4 4 0 0 1 4-4h12M7 22l-3-3 3-3M20 12v3a4 4 0 0 1-4 4H4" />
              {#if player.repeat === 'one'}<circle cx="12" cy="12.5" r="2" fill="currentColor" />{/if}
            </svg>
          </button>
        </div>

        <!-- Volume and stream quality are available here too; the dock is not mounted on this route. -->
        <div class="flex w-full max-w-[24rem] items-center gap-3">
          <button type="button" onclick={() => player.setMuted(!player.muted)} class="grid h-9 w-9 place-items-center rounded-full text-ink-dim hover:text-ink" aria-label={player.muted ? 'Unmute' : 'Mute'}>
            <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true">
              <path d="M11 5 6 9H3v6h3l5 4z" />
              {#if player.muted || player.volume === 0}<path d="M16 9l5 6M21 9l-5 6" />{:else}<path d="M16 8a5 5 0 0 1 0 8" />{/if}
            </svg>
          </button>
          <input
            type="range"
            min="0"
            max="1"
            step="0.01"
            value={player.volume}
            oninput={(e) => player.setVolume(Number((e.currentTarget as HTMLInputElement).value))}
            class="min-w-0 flex-1"
            aria-label="Volume"
          />
          <label class="flex items-center gap-1">
            <span class="sr-only">Stream quality</span>
            <select
              value={player.quality}
              onchange={(e) => player.setQuality((e.currentTarget as HTMLSelectElement).value as 'direct' | 'opus160' | 'opus96')}
              class="rounded-md border border-line bg-surface-2/70 px-2 py-1 text-[11px] text-ink-dim focus:border-accent focus:outline-none"
            >
              <option value="direct">Direct</option>
              <option value="opus160">Opus 160k</option>
              <option value="opus96">Opus 96k</option>
            </select>
          </label>
        </div>

        {#if nextTrack}
          <button
            type="button"
            onclick={() => player.next()}
            class="flex w-full max-w-[24rem] items-center gap-2 rounded-lg border border-line/60 bg-surface-1/40 p-2 text-left hover:border-accent/30"
          >
            <span class="h-9 w-9 shrink-0 overflow-hidden rounded ring-1 ring-line">
              <Cover id={nextTrack.albumId} size={80} rounded="rounded-none" />
            </span>
            <span class="min-w-0">
              <span class="block text-[10px] uppercase tracking-wider text-ink-dim">Next up</span>
              <span class="block truncate text-xs text-ink">{nextTrack.title}</span>
              <span class="block truncate text-[11px] text-ink-dim">{nextTrack.artist}</span>
            </span>
          </button>
        {/if}
      </section>

      <!-- Right: lyrics -->
      <section class="flex flex-col pb-2 md:min-h-0 md:h-full" aria-labelledby="lyrics-heading">
        <div class="mb-2 flex flex-wrap items-center gap-2">
          <h2 id="lyrics-heading" class="mr-auto flex items-center gap-2 text-xs font-medium uppercase tracking-[0.18em] text-ink-dim">
            {synced ? 'Synced lyrics' : 'Lyrics'}
            {#if doc?.lang && doc.lang !== 'und' && doc.lang !== 'multi'}
              <span class="rounded border border-line px-1 py-0.5 font-mono text-[10px] normal-case tracking-normal text-ink-dim">{doc.lang}</span>
            {/if}
            {#if doc?.found && doc.source}
              <span class="hidden rounded border border-line px-1 py-0.5 text-[10px] normal-case tracking-normal text-ink-dim sm:inline">{sourceLabel(doc.source)}</span>
            {/if}
          </h2>

          {#if synced}
            <div class="flex items-center gap-1" role="group" aria-label="Lyrics timing offset">
              <button type="button" onclick={() => nudge(-500)} class="grid h-7 w-7 place-items-center rounded border border-line text-ink-dim hover:text-ink" aria-label="Show lyrics 0.5 seconds earlier">−</button>
              <button
                type="button"
                onclick={resetNudge}
                class="min-w-12 rounded border border-line px-2 py-1 font-mono text-[11px] text-ink-dim hover:text-ink"
                title="Timing offset for this track"
              >{offsetLabel}</button>
              <button type="button" onclick={() => nudge(500)} class="grid h-7 w-7 place-items-center rounded border border-line text-ink-dim hover:text-ink" aria-label="Show lyrics 0.5 seconds later">+</button>
            </div>
          {/if}

          <div class="flex items-center gap-1" role="group" aria-label="Text size">
            {#each [{ id: 'sm', label: 'A−' }, { id: 'md', label: 'A' }, { id: 'lg', label: 'A+' }] as option (option.id)}
              <button
                type="button"
                onclick={() => setFontSize(option.id as 'sm' | 'md' | 'lg')}
                aria-pressed={fontSize === option.id}
                class="grid h-7 w-7 place-items-center rounded border text-[11px] {fontSize === option.id ? 'border-accent/40 text-accent' : 'border-line text-ink-dim hover:text-ink'}"
              >{option.label}</button>
            {/each}
          </div>

          {#if status !== 'ready' || !doc?.found}
            <button
              type="button"
              onclick={retryLyrics}
              disabled={retrying}
              class="rounded border border-line px-2 py-1 text-[11px] text-ink-dim hover:border-accent/40 hover:text-accent disabled:opacity-40"
              title="Look for lyrics again"
            >{retrying ? 'Looking…' : 'Retry'}</button>
          {/if}
        </div>

        {#if !following && activeIndex >= 0}
          <button
            type="button"
            onclick={jumpToCurrent}
            class="mb-2 self-center rounded-full border border-line bg-surface-1/80 px-3 py-1 text-[11px] text-accent hover:border-accent/40"
          >Jump to current line</button>
        {/if}

        <div class="relative min-h-0 flex-1">
          <div
            bind:this={lyricsBox}
            onwheel={markUserScroll}
            ontouchstart={markUserScroll}
            onpointerdown={markUserScroll}
            class="max-h-[42vh] min-h-0 overflow-y-auto overscroll-contain rounded-xl border border-line/60 bg-surface-1/30 px-4 py-5 md:absolute md:inset-0 md:max-h-none"
            aria-live="off"
            role="group"
            aria-label="Lyrics lines"
          >
            {#if status === 'loading'}
              <div class="space-y-3 py-4" aria-busy="true">
                {#each Array(6) as _, i (i)}
                  <div class="h-4 animate-pulse rounded bg-surface-2" style="width: {55 + ((i * 13) % 40)}%"></div>
                {/each}
              </div>
            {:else if status === 'error'}
              <div class="py-8 text-center">
                <p class="text-sm text-red-300">Lyrics could not be loaded.</p>
                <button type="button" onclick={retryLyrics} class="mt-2 rounded-lg border border-line px-3 py-1.5 text-xs text-ink-dim hover:text-ink">Try again</button>
              </div>
            {:else if status === 'none' || !doc?.found}
              <div class="py-8 text-center">
                <p class="text-sm text-ink-dim">No lyrics found for this track.</p>
                <p class="mt-1 text-xs text-ink-dim">Providers were asked; a different version of the song may have them.</p>
                <button type="button" onclick={retryLyrics} disabled={retrying} class="mt-2 rounded-lg border border-line px-3 py-1.5 text-xs text-ink-dim hover:text-ink disabled:opacity-40">
                  {retrying ? 'Looking…' : 'Retry'}
                </button>
              </div>
            {:else if !synced}
              <div class="{fontSizeClass} whitespace-pre-line leading-relaxed text-ink">{doc.plain || lines.map((l) => l.value).join('\\n')}</div>
            {:else}
              <div class="space-y-2">
                {#each lines as line, i (i)}
                  {@const active = i === activeIndex}
                  <button
                    type="button"
                    bind:this={lineEls[i]}
                    tabindex={active || (activeIndex < 0 && i === 0) ? 0 : -1}
                    aria-current={active ? 'true' : undefined}
                    onclick={() => seekLine(line, i)}
                    onkeydown={(e) => onLineKey(e, i)}
                    class="relative block w-full rounded-md py-0.5 pl-3 pr-2 text-left leading-relaxed transition-colors {fontSizeClass}
                      {active ? 'bg-accent/10 font-medium text-accent' : 'text-ink-dim hover:text-ink'}"
                  >
                    {#if active}
                      <span class="absolute left-0 top-1/2 h-4 w-0.5 -translate-y-1/2 rounded-full bg-accent" aria-hidden="true"></span>
                    {/if}
                    {line.value || ' '}
                  </button>
                {/each}
              </div>
            {/if}
          </div>
        </div>

        {#if synced}
          <p class="mt-2 text-center text-[11px] text-ink-dim">Select a line to jump to it · ↑↓ moves through the lines</p>
        {/if}
      </section>
    </div>
  {/if}
</div>
