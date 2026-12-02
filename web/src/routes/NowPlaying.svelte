<script lang="ts">
  import { onMount } from 'svelte'
  import { setPageTitle } from '../lib/title.svelte'
  import { subsonic, type Lyrics } from '../lib/api'
  import { fmtQuality, fmtTime, pct } from '../lib/format'
  import { player } from '../lib/player.svelte'
  import { followLink, router } from '../lib/router.svelte'
  import { toast } from '../lib/toast.svelte'
  import Cover from '../components/Cover.svelte'
  import Telemetry from '../components/Telemetry.svelte'

  let doc = $state<Lyrics | null>(null)
  let lyricsStatus = $state<'idle' | 'loading' | 'ready' | 'none' | 'error'>('idle')
  let starred = $state<Record<string, boolean>>({})
  let lineEls: HTMLElement[] = []
  let token = 0

  const track = $derived(player.current)
  const lines = $derived(doc?.line ?? [])
  const isStarred = $derived(track ? (starred[track.id] ?? !!track.starredAt) : false)

  const activeIndex = $derived.by(() => {
    if (!doc?.synced || lines.length === 0) return -1
    const ms = player.position * 1000
    let idx = -1
    for (let i = 0; i < lines.length; i++) {
      if ((lines[i].start ?? 0) <= ms) idx = i
      else break
    }
    return idx
  })

  onMount(() => {
    setPageTitle('Now Playing')
  })

  $effect(() => {
    const id = track?.id
    const mine = ++token
    doc = null
    lyricsStatus = id ? 'loading' : 'idle'
    if (!id) return
    void (async () => {
      try {
        const fetched = await subsonic.lyrics(id)
        if (mine !== token) return
        doc = fetched
        lyricsStatus = fetched ? 'ready' : 'none'
      } catch {
        if (mine !== token) return
        lyricsStatus = 'error'
      }
    })()
  })

  $effect(() => {
    const i = activeIndex
    lineEls[i]?.scrollIntoView({ block: 'center', behavior: 'smooth' })
  })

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

  function onScrub(e: PointerEvent) {
    const el = e.currentTarget as HTMLElement
    const rect = el.getBoundingClientRect()
    const ratio = Math.min(1, Math.max(0, (e.clientX - rect.left) / rect.width))
    player.seek(ratio * player.duration)
  }
</script>

<div class="fixed inset-0 z-40 flex flex-col bg-surface-0">
  <div class="ambient-glow pointer-events-none absolute inset-0 opacity-60" aria-hidden="true"></div>

  <header class="relative flex items-center justify-between px-4 py-3 sm:px-6">
    <button
      type="button"
      onclick={() => router.back('/')}
      class="flex items-center gap-1.5 rounded-full border border-line bg-surface-1/60 px-3 py-1.5 text-xs text-ink-dim hover:text-ink"
    >
      <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true"><path d="M15 6l-6 6 6 6" /></svg>
      Back
    </button>
    <span class="text-[11px] uppercase tracking-[0.2em] text-ink-dim">Now playing</span>
    <button
      type="button"
      onclick={() => player.queueOpen = !player.queueOpen}
      class="rounded-full border border-line bg-surface-1/60 p-2 text-ink-dim hover:text-ink"
      title="Queue"
      aria-label="Queue"
    >
      <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true"><path d="M4 6h16M4 12h16M4 18h10" /></svg>
    </button>
  </header>

  {#if !track}
    <div class="relative grid flex-1 place-items-center">
      <div class="text-center">
        <p class="text-sm text-ink-dim">Nothing is playing.</p>
        <a href="/library" onclick={(e) => followLink(e, '/library')} class="mt-2 inline-block text-xs text-accent hover:underline">
          Browse the library
        </a>
      </div>
    </div>
  {:else}
    <div class="relative grid min-h-0 flex-1 grid-cols-1 gap-6 overflow-y-auto px-4 pb-6 sm:px-8 lg:grid-cols-[minmax(0,420px)_minmax(0,1fr)] lg:overflow-hidden lg:gap-10 lg:px-12">
      <div class="flex min-h-0 flex-col items-center justify-center gap-4">
        <div class="aspect-square w-full max-w-[min(420px,45vh)] overflow-hidden rounded-2xl shadow-2xl ring-1 ring-white/5">
          <Cover id={track.albumId} size={900} rounded="rounded-none" alt="{track.title} cover" />
        </div>

        <div class="w-full max-w-[420px] text-center lg:text-left">
          <h1 class="truncate text-xl font-semibold tracking-tight text-ink">{track.title}</h1>
          <p class="truncate text-sm text-ink-dim">
            {#if track.artistId}
              <a href="/artists/{track.artistId}" onclick={(e) => followLink(e, `/artists/${track.artistId}`)} class="hover:text-ink hover:underline">
                {track.artist}
              </a>
            {:else}
              {track.artist}
            {/if}
            {#if track.album && track.albumId}
              <span class="text-line"> — </span>
              <a href="/albums/{track.albumId}" onclick={(e) => followLink(e, `/albums/${track.albumId}`)} class="hover:text-ink hover:underline">
                {track.album}
              </a>
            {/if}
          </p>
          <div class="mt-2 flex flex-wrap items-center justify-center gap-2 lg:justify-start">
            <span class="rounded border border-line bg-surface-1/60 px-1.5 py-0.5 font-mono text-[11px] text-ink-dim">{fmtQuality(track)}</span>
            <Telemetry {track} tone="bright" />
            {#if track.lufs}
              <span class="rounded border border-line px-1.5 py-0.5 font-mono text-[11px] text-ink-dim">{track.lufs.toFixed(1)} LUFS</span>
            {/if}
          </div>
        </div>

        <!-- Scrubber -->
        <div class="flex w-full max-w-[420px] items-center gap-2">
          <span class="w-10 text-right font-mono text-[11px] text-ink-dim tabular">{fmtTime(player.position)}</span>
          <div
            class="group relative h-6 flex-1 cursor-pointer touch-none"
            role="slider"
            tabindex="0"
            aria-label="Seek"
            aria-valuemin="0"
            aria-valuemax={Math.round(player.duration)}
            aria-valuenow={Math.round(player.position)}
            aria-valuetext="{fmtTime(player.position)} of {fmtTime(player.duration)}"
            onpointerdown={(e) => {
              ;(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
              onScrub(e)
            }}
            onpointermove={(e) => {
              if (e.buttons === 1) onScrub(e)
            }}
            onkeydown={(e) => {
              if (e.key === 'ArrowRight') {
                e.preventDefault()
                player.seek(player.position + 5)
              }
              if (e.key === 'ArrowLeft') {
                e.preventDefault()
                player.seek(player.position - 5)
              }
            }}
          >
            <div class="absolute inset-x-0 top-1/2 h-1.5 -translate-y-1/2 rounded-full bg-line">
              <div class="absolute inset-y-0 left-0 rounded-full bg-accent" style="width: {pct(player.progress)}%"></div>
            </div>
            <div class="absolute top-1/2 h-3 w-3 -translate-x-1/2 -translate-y-1/2 rounded-full bg-accent opacity-0 group-hover:opacity-100 group-focus-visible:opacity-100" style="left: {pct(player.progress)}%"></div>
          </div>
          <span class="w-10 font-mono text-[11px] text-ink-dim tabular">{fmtTime(player.duration)}</span>
        </div>

        <div class="flex w-full max-w-[420px] items-center justify-center gap-2 lg:justify-start">
          <button
            type="button"
            onclick={() => player.toggleShuffle()}
            class="rounded-full p-2 {player.shuffle ? 'text-accent' : 'text-ink-dim hover:text-ink'}"
            title="Shuffle"
            aria-pressed={player.shuffle}
            aria-label="Shuffle"
          >
            <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true"><path d="M16 4h4v4M20 4l-6 6M4 20l6-6M16 20h4v-4M20 20l-5-5M4 4l5 5" /></svg>
          </button>
          <button type="button" onclick={() => player.prev()} class="min-h-11 min-w-11 rounded-full p-2 text-ink-dim hover:text-ink" title="Previous" aria-label="Previous track">
            <svg viewBox="0 0 24 24" class="mx-auto h-5 w-5" fill="currentColor" aria-hidden="true"><path d="M6 5h2v14H6zm3 7 9-7v14z" /></svg>
          </button>
          <button
            type="button"
            onclick={() => player.toggle()}
            class="grid h-12 w-12 place-items-center rounded-full bg-accent text-surface-0"
            title={player.playing ? 'Pause' : 'Play'}
            aria-label={player.playing ? 'Pause' : 'Play'}
          >
            {#if player.playing}
              <svg viewBox="0 0 24 24" class="h-5 w-5" fill="currentColor" aria-hidden="true"><path d="M7 5h4v14H7zM13 5h4v14h-4z" /></svg>
            {:else}
              <svg viewBox="0 0 24 24" class="ml-0.5 h-5 w-5" fill="currentColor" aria-hidden="true"><path d="M8 5v14l11-7z" /></svg>
            {/if}
          </button>
          <button type="button" onclick={() => player.next()} class="min-h-11 min-w-11 rounded-full p-2 text-ink-dim hover:text-ink" title="Next" aria-label="Next track">
            <svg viewBox="0 0 24 24" class="mx-auto h-5 w-5" fill="currentColor" aria-hidden="true"><path d="M16 5h2v14h-2zM6 5l9 7-9 7z" /></svg>
          </button>
          <button
            type="button"
            onclick={() => player.cycleRepeat()}
            class="rounded-full p-2 {player.repeat === 'off' ? 'text-ink-dim hover:text-ink' : 'text-accent'}"
            title="Repeat: {player.repeat}"
            aria-label="Repeat: {player.repeat}"
          >
            <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true">
              <path d="M17 2l3 3-3 3M4 12V9a4 4 0 0 1 4-4h12M7 22l-3-3 3-3M20 12v3a4 4 0 0 1-4 4H4" />
            </svg>
          </button>
          <button
            type="button"
            onclick={toggleStar}
            class="rounded-full p-2 {isStarred ? 'text-accent' : 'text-ink-dim hover:text-ink'}"
            title={isStarred ? 'Remove from favourites' : 'Add to favourites'}
            aria-pressed={isStarred}
            aria-label="Favourite"
          >
            <svg viewBox="0 0 24 24" class="h-4 w-4" fill={isStarred ? 'currentColor' : 'none'} stroke="currentColor" stroke-width="1.6" aria-hidden="true"><path d="M12 20s-7-4.4-7-9.2A4 4 0 0 1 12 8a4 4 0 0 1 7 2.8C19 15.6 12 20 12 20Z" /></svg>
          </button>
        </div>

        <div class="hidden w-full max-w-[420px] items-center gap-2 lg:flex">
          <button type="button" onclick={() => player.setMuted(!player.muted)} class="rounded-full p-1.5 text-ink-dim hover:text-ink" aria-label={player.muted ? 'Unmute' : 'Mute'}>
            <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true">
              <path d="M11 5 6 9H3v6h3l5 4zM16 8a5 5 0 0 1 0 8" />
            </svg>
          </button>
          <input
            type="range"
            min="0"
            max="1"
            step="0.01"
            value={player.volume}
            oninput={(e) => player.setVolume(Number((e.currentTarget as HTMLInputElement).value))}
            class="w-full"
            aria-label="Volume"
          />
        </div>
      </div>

      <div class="flex min-h-0 flex-col lg:h-full">
        <div class="mb-2 flex items-center justify-between">
          <h2 class="text-xs uppercase tracking-[0.2em] text-ink-dim">
            {doc?.synced ? 'Synced lyrics' : 'Lyrics'}
          </h2>
          {#if doc?.lang}<span class="font-mono text-[10px] text-ink-dim">{doc.lang}</span>{/if}
        </div>

        <div class="min-h-0 flex-1 overflow-y-auto rounded-xl border border-line/60 bg-surface-1/30 px-4 py-6" aria-live="off">
          {#if lyricsStatus === 'error'}
            <p class="py-10 text-center text-sm text-red-300">Lyrics could not be loaded. Check the server connection.</p>
          {:else if lyricsStatus === 'none'}
            <p class="py-10 text-center text-sm text-ink-dim">No lyrics found for this track.</p>
          {:else if lyricsStatus === 'loading'}
            <p class="py-10 text-center text-sm text-ink-dim">Looking for lyrics…</p>
          {:else if lines.length > 0}
            <div class="space-y-3">
              {#each lines as line, i (i)}
                {@const active = i === activeIndex}
                <button
                  type="button"
                  bind:this={lineEls[i]}
                  onclick={() => {
                    if (line.start != null) player.seek(line.start / 1000)
                  }}
                  class="block w-full text-left text-base leading-relaxed transition-colors sm:text-lg
                    {active ? 'text-accent' : doc?.synced ? 'text-ink-dim hover:text-ink' : 'text-ink'}"
                >
                  {line.value || ' '}
                </button>
              {/each}
            </div>
          {/if}
        </div>
        {#if doc?.synced}
          <p class="mt-2 text-center text-[11px] text-ink-dim">Select a line to jump to it.</p>
        {/if}
      </div>
    </div>
  {/if}
</div>
