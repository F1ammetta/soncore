<script lang="ts">
  import { onMount } from 'svelte'
  import { setPageTitle } from '../lib/title.svelte'
  import { api, type PlaybackEvent, type ScanStatus, type Stats } from '../lib/api'
  import { fmtMs, fmtTime } from '../lib/format'
  import { followLink } from '../lib/router.svelte'
  import { toast } from '../lib/toast.svelte'
  import Skeleton from '../components/Skeleton.svelte'

  let stats = $state<Stats | null>(null)
  let history = $state<PlaybackEvent[]>([])
  let scan = $state<ScanStatus | null>(null)
  let loading = $state(true)
  let error = $state<string | null>(null)
  let starting = $state(false)

  onMount(() => {
    setPageTitle('Telemetry')
    void load()
  })

  async function load() {
    loading = true
    error = null
    try {
      const [s, h, sc] = await Promise.all([api.stats(), api.history(40), api.scan()])
      stats = s
      history = h.events
      scan = sc
    } catch (err) {
      error = err instanceof Error ? err.message : 'could not load telemetry'
    } finally {
      loading = false
    }
  }

  async function startScan() {
    starting = true
    try {
      scan = await api.startScan()
      toast.success('Scan started')
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'could not start the scan')
    } finally {
      starting = false
    }
  }

  const pct = (part: number | undefined, total: number | undefined) =>
    total && part != null ? Math.round((part / total) * 100) : 0
</script>

<div class="mx-auto w-full max-w-6xl px-4 py-6 sm:px-6">
  <header class="mb-5 flex flex-wrap items-end justify-between gap-3">
    <div>
      <h1 id="page-title" tabindex="-1" class="text-xl font-semibold tracking-tight text-ink outline-none sm:text-2xl">Telemetry</h1>
      <p class="mt-1 text-sm text-ink-dim">What the server knows about the library and how it is being listened to.</p>
    </div>
    <button
      type="button"
      onclick={startScan}
      disabled={starting || scan?.scanning}
      class="rounded-lg border border-line px-3 py-1.5 text-xs text-ink-dim hover:border-accent/40 hover:text-accent disabled:opacity-40"
    >{scan?.scanning ? 'Scanning…' : starting ? 'Starting…' : 'Scan now'}</button>
  </header>

  {#if error}
    <div class="mb-3 flex items-center gap-3 rounded-lg border border-red-500/30 bg-red-950/20 px-3 py-2 text-xs text-red-200">
      <span class="flex-1">{error}</span>
      <button type="button" class="underline" onclick={() => void load()}>Retry</button>
    </div>
  {/if}

  {#if loading}
    <Skeleton rows={8} />
  {:else if stats}
    <section class="mb-6 grid grid-cols-2 gap-3 sm:grid-cols-4" aria-label="Library counters">
      {#each [
        { label: 'Tracks', value: stats.library.tracks },
        { label: 'Albums', value: stats.library.albums },
        { label: 'Artists', value: stats.library.artists },
        { label: 'Genres', value: stats.library.genres },
      ] as card (card.label)}
        <div class="rounded-xl border border-line bg-surface-1/60 p-3">
          <p class="text-[11px] uppercase tracking-wider text-ink-dim">{card.label}</p>
          <p class="mt-1 font-mono text-lg text-ink tabular">{card.value.toLocaleString()}</p>
        </div>
      {/each}
    </section>

    <section class="mb-6 rounded-xl border border-line bg-surface-1/60 p-4" aria-labelledby="coverage-heading">
      <h2 id="coverage-heading" class="mb-3 text-sm font-medium text-ink">Analysis coverage</h2>
      <div class="space-y-3">
        {#each [
          { label: 'Acoustic features', part: stats.library.analysed, total: stats.library.tracks },
          { label: 'CLAP embeddings', part: stats.library.embedded, total: stats.library.tracks },
        ] as row (row.label)}
          <div class="flex items-center gap-3">
            <span class="w-36 shrink-0 text-xs text-ink-dim">{row.label}</span>
            <div class="h-2 flex-1 overflow-hidden rounded-full bg-surface-2">
              <div class="h-full rounded-full bg-accent/70" style="width: {pct(row.part, row.total)}%"></div>
            </div>
            <span class="w-20 text-right font-mono text-[11px] text-ink-dim tabular">
              {pct(row.part, row.total)}% ({row.part?.toLocaleString() ?? 0})
            </span>
          </div>
        {/each}
      </div>
      {#if scan}
        <p class="mt-3 text-[11px] text-ink-dim">
          {scan.scanning ? 'Scanning now' : 'Idle'}
          {scan.lastScan ? ` · last scan ${fmtTime(Math.max(0, Date.now() / 1000 - scan.lastScan))} ago` : ''}
          · {scan.count.toLocaleString()} files indexed
        </p>
      {/if}
    </section>

    <section class="mb-6 grid grid-cols-2 gap-3 sm:grid-cols-4" aria-label="Listening counters">
      {#each [
        { label: 'Plays', value: stats.playback.events.toLocaleString() },
        { label: 'Skip rate', value: `${Math.round(stats.playback.skipRate * 100)}%` },
        { label: 'Avg completion', value: `${Math.round(stats.playback.avgCompletion * 100)}%` },
        { label: 'Playlists', value: stats.library.playlists.toLocaleString() },
      ] as card (card.label)}
        <div class="rounded-xl border border-line bg-surface-1/60 p-3">
          <p class="text-[11px] uppercase tracking-wider text-ink-dim">{card.label}</p>
          <p class="mt-1 font-mono text-lg text-ink tabular">{card.value}</p>
        </div>
      {/each}
    </section>

    <div class="grid gap-6 lg:grid-cols-2">
      <section aria-labelledby="top-heading">
        <h2 id="top-heading" class="mb-2 text-sm font-medium text-ink">Most played</h2>
        {#if stats.topTracks.length > 0}
          <ol class="overflow-hidden rounded-xl border border-line bg-surface-1/60">
            {#each stats.topTracks.slice(0, 10) as row (row.trackId)}
              <li class="flex items-center gap-3 border-b border-line/40 px-3 py-2 last:border-b-0">
                <a
                  href="/tracks/{row.trackId}"
                  onclick={(e) => followLink(e, `/tracks/${row.trackId}`)}
                  class="min-w-0 flex-1 hover:underline"
                >
                  <span class="block truncate text-xs text-ink">{row.title}</span>
                  <span class="block truncate text-[11px] text-ink-dim">{row.artist}</span>
                </a>
                <span class="font-mono text-[11px] text-ink-dim tabular">{row.plays} plays</span>
                <span class="hidden w-14 text-right font-mono text-[11px] text-ink-dim tabular sm:block">
                  {Math.round(row.avgCompletion * 100)}%
                </span>
              </li>
            {/each}
          </ol>
        {:else}
          <p class="rounded-xl border border-dashed border-line px-4 py-6 text-center text-sm text-ink-dim">No plays recorded yet.</p>
        {/if}
      </section>

      <section aria-labelledby="history-heading">
        <h2 id="history-heading" class="mb-2 text-sm font-medium text-ink">Recent plays</h2>
        {#if history.length > 0}
          <ol class="max-h-[420px] overflow-y-auto rounded-xl border border-line bg-surface-1/60">
            {#each history.slice(0, 30) as event (event.trackId + event.startedAt)}
              <li class="flex items-center gap-3 border-b border-line/40 px-3 py-2 last:border-b-0">
                <a
                  href="/tracks/{event.trackId}"
                  onclick={(e) => followLink(e, `/tracks/${event.trackId}`)}
                  class="min-w-0 flex-1 hover:underline"
                >
                  <span class="block truncate text-xs text-ink">{event.title}</span>
                  <span class="block truncate text-[11px] text-ink-dim">{event.artist}</span>
                </a>
                <span class="font-mono text-[11px] text-ink-dim tabular">{fmtMs(event.playedMs)}</span>
                {#if event.skipped}
                  <span class="rounded bg-amber-500/10 px-1.5 py-0.5 text-[10px] text-amber-300">skip</span>
                {/if}
              </li>
            {/each}
          </ol>
        {:else}
          <p class="rounded-xl border border-dashed border-line px-4 py-6 text-center text-sm text-ink-dim">No history yet.</p>
        {/if}
      </section>
    </div>
  {/if}
</div>
