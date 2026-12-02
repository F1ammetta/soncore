<script lang="ts">
  import { coverUrl, lyrics, type Lyrics } from '../lib/api'
  import { fmtQuality, fmtTime } from '../lib/format'
  import { player } from '../lib/player.svelte'
  import { router } from '../lib/router.svelte'
  import Telemetry from '../components/Telemetry.svelte'

  let doc = $state<Lyrics | null>(null)
  let lyricsError = $state(false)
  let lineEls: HTMLElement[] = []

  const track = $derived(player.current)
  const lines = $derived(doc?.line ?? [])
  const cover = $derived(coverUrl(track?.albumId, 900))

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

  $effect(() => {
    const id = track?.id
    doc = null
    lyricsError = false
    if (!id) return
    void (async () => {
      const fetched = await lyrics(id)
      doc = fetched
      lyricsError = fetched === null
    })()
  })

  $effect(() => {
    const i = activeIndex
    const el = i >= 0 ? lineEls[i] : null
    el?.scrollIntoView({ block: 'center', behavior: 'smooth' })
  })
</script>

<div class="fixed inset-0 z-40 flex flex-col bg-surface-0">
  <div class="ambient-glow pointer-events-none absolute inset-0 opacity-70"></div>

  <header class="relative flex items-center justify-between px-4 py-3 sm:px-6">
    <span class="text-[11px] uppercase tracking-[0.2em] text-ink-faint">Now playing</span>
    <button
      type="button"
      onclick={() => router.go('/')}
      class="rounded-full border border-line bg-surface-1/60 p-2 text-ink-dim hover:text-ink"
      title="Close"
    >
      <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.6"><path d="M6 6l12 12M18 6 6 18" /></svg>
    </button>
  </header>

  {#if !track}
    <div class="relative grid flex-1 place-items-center">
      <p class="text-sm text-ink-faint">Nothing is playing.</p>
    </div>
  {:else}
    <div class="relative grid min-h-0 flex-1 grid-cols-1 gap-6 px-4 pb-4 sm:px-8 lg:grid-cols-[minmax(0,420px)_minmax(0,1fr)] lg:gap-10 lg:px-12">
      <!-- Cover + identity -->
      <div class="flex min-h-0 flex-col items-center justify-center gap-4">
        <div class="relative aspect-square w-full max-w-[420px] overflow-hidden rounded-2xl shadow-2xl ring-1 ring-white/5">
          {#if cover}
            <img src={cover} alt="" class="h-full w-full object-cover" />
          {/if}
        </div>

        <div class="w-full max-w-[420px] text-center lg:text-left">
          <h1 class="truncate text-xl font-semibold tracking-tight text-ink">{track.title}</h1>
          <p class="truncate text-sm text-ink-dim">
            {track.artist}{track.album ? ` — ${track.album}` : ''}
          </p>
          <div class="mt-2 flex flex-wrap items-center justify-center gap-2 lg:justify-start">
            <span class="rounded border border-line bg-surface-1/60 px-1.5 py-0.5 font-mono text-[11px] text-ink-dim">
              {fmtQuality(track)}
            </span>
            <Telemetry {track} tone="bright" />
            {#if track.lufs}
              <span class="rounded border border-line px-1.5 py-0.5 font-mono text-[11px] text-ink-faint">
                {track.lufs.toFixed(1)} LUFS
              </span>
            {/if}
          </div>
        </div>

        <div class="flex w-full max-w-[420px] items-center justify-center gap-4 lg:justify-start">
          <button type="button" onclick={() => player.prev()} class="rounded-full p-2 text-ink-dim hover:text-ink" title="Previous">
            <svg viewBox="0 0 24 24" class="h-5 w-5" fill="currentColor"><path d="M6 5h2v14H6zm3 7 9-7v14z" /></svg>
          </button>
          <button
            type="button"
            onclick={() => player.toggle()}
            class="grid h-12 w-12 place-items-center rounded-full bg-accent text-surface-0"
            title={player.playing ? 'Pause' : 'Play'}
          >
            {#if player.playing}
              <svg viewBox="0 0 24 24" class="h-5 w-5" fill="currentColor"><path d="M7 5h4v14H7zM13 5h4v14h-4z" /></svg>
            {:else}
              <svg viewBox="0 0 24 24" class="ml-0.5 h-5 w-5" fill="currentColor"><path d="M8 5v14l11-7z" /></svg>
            {/if}
          </button>
          <button type="button" onclick={() => player.next()} class="rounded-full p-2 text-ink-dim hover:text-ink" title="Next">
            <svg viewBox="0 0 24 24" class="h-5 w-5" fill="currentColor"><path d="M16 5h2v14h-2zM6 5l9 7-9 7z" /></svg>
          </button>
          <span class="ml-2 font-mono text-[11px] text-ink-faint tabular">
            {fmtTime(player.position)} / {fmtTime(player.duration)}
          </span>
        </div>
      </div>

      <!-- Lyrics -->
      <div class="flex min-h-0 flex-col">
        <div class="mb-2 flex items-center justify-between">
          <h2 class="text-xs uppercase tracking-[0.2em] text-ink-faint">
            {doc?.synced ? 'Synced lyrics' : 'Lyrics'}
          </h2>
          {#if doc?.lang}<span class="font-mono text-[10px] text-ink-faint">{doc.lang}</span>{/if}
        </div>

        <div class="min-h-0 flex-1 overflow-y-auto rounded-xl border border-line/60 bg-surface-1/30 px-4 py-6">
          {#if lyricsError}
            <p class="py-10 text-center text-sm text-ink-faint">No lyrics found for this track.</p>
          {:else if !doc}
            <p class="py-10 text-center text-sm text-ink-faint">Loading lyrics…</p>
          {:else if lines.length === 0}
            <p class="py-10 text-center text-sm text-ink-faint">Empty lyrics document.</p>
          {:else}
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
                    {active ? 'text-accent' : doc.synced ? 'text-ink-dim hover:text-ink' : 'text-ink'}"
                >
                  {line.value || ' '}
                </button>
              {/each}
            </div>
          {/if}
        </div>
        {#if doc?.synced}
          <p class="mt-2 text-center text-[11px] text-ink-faint">Click a line to jump.</p>
        {/if}
      </div>
    </div>
  {/if}
</div>
