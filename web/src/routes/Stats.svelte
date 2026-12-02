<script lang="ts">
  import { api, type PlaybackEvent, type Stats } from '../lib/api'
  import { pct } from '../lib/format'

  let stats = $state<Stats | null>(null)
  let history = $state<PlaybackEvent[]>([])
  let loading = $state(true)
  let error = $state<string | null>(null)

  $effect(() => {
    void (async () => {
      try {
        const [s, h] = await Promise.all([api.stats(), api.history(40)])
        stats = s
        history = h.events
      } catch (err) {
        error = err instanceof Error ? err.message : 'could not load telemetry'
      } finally {
        loading = false
      }
    })()
  })

  const cards = $derived(
    stats
      ? [
          { label: 'Tracks', value: stats.library.tracks },
          { label: 'Albums', value: stats.library.albums },
          { label: 'Artists', value: stats.library.artists },
          { label: 'Genres', value: stats.library.genres },
          { label: 'Analysed', value: `${stats.library.analysed} / ${stats.library.tracks}` },
          { label: 'Embedded', value: `${stats.library.embedded} / ${stats.library.tracks}` },
        ]
      : [],
  )
</script>

<div class="mx-auto max-w-4xl px-4 py-6 sm:px-6">
  <header class="mb-5">
    <h1 class="text-2xl font-semibold tracking-tight text-ink">Telemetry</h1>
    <p class="mt-1 text-sm text-ink-dim">Library coverage and how listening actually goes.</p>
  </header>

  {#if error}
    <p class="mb-3 text-xs text-red-400">{error}</p>
  {/if}

  {#if loading || !stats}
    <p class="py-10 text-center text-sm text-ink-faint">Loading…</p>
  {:else}
    <div class="mb-6 grid grid-cols-2 gap-2 sm:grid-cols-3">
      {#each cards as card (card.label)}
        <div class="rounded-xl border border-line bg-surface-1/50 px-3 py-3">
          <p class="text-[11px] uppercase tracking-wider text-ink-faint">{card.label}</p>
          <p class="mt-1 font-mono text-lg text-ink tabular">{card.value}</p>
        </div>
      {/each}
    </div>

    <section class="mb-6 rounded-xl border border-line bg-surface-1/50 p-4">
      <h2 class="mb-3 text-sm font-medium text-ink">Playback</h2>
      <div class="grid grid-cols-3 gap-3 text-center">
        <div>
          <p class="font-mono text-lg text-ink tabular">{stats.playback.events}</p>
          <p class="text-[11px] text-ink-faint">events</p>
        </div>
        <div>
          <p class="font-mono text-lg text-ink tabular">{pct(stats.playback.avgCompletion)}%</p>
          <p class="text-[11px] text-ink-faint">avg completion</p>
        </div>
        <div>
          <p class="font-mono text-lg tabular {stats.playback.skipRate > 0.3 ? 'text-amber-400' : 'text-ink'}">
            {pct(stats.playback.skipRate)}%
          </p>
          <p class="text-[11px] text-ink-faint">skip rate</p>
        </div>
      </div>
      <p class="mt-3 border-t border-line/50 pt-2 text-[11px] text-ink-faint">
        {stats.playback.positioned} of {stats.playback.events} plays reported a position.
        {#if stats.playback.events > 0 && stats.playback.positioned * 2 < stats.playback.events}
          <span class="text-amber-400">
            Without positions, completion and skip detection fall back to repeated plays —
            the client needs to send <code>reportPlayback</code>.
          </span>
        {/if}
      </p>
    </section>

    <section class="mb-6">
      <h2 class="mb-3 text-sm font-medium text-ink">Recent plays</h2>
      {#if history.length === 0}
        <p class="rounded-xl border border-dashed border-line px-4 py-6 text-center text-sm text-ink-faint">
          No plays recorded yet.
        </p>
      {:else}
        <ol class="overflow-hidden rounded-xl border border-line bg-surface-1/50">
          {#each history as e (e.trackId + e.startedAt)}
            <li class="flex items-center gap-3 border-b border-line/40 px-3 py-2 last:border-b-0">
              <span class="w-24 shrink-0 font-mono text-[10px] text-ink-faint tabular">
                {new Date(e.startedAt * 1000).toLocaleString(undefined, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' })}
              </span>
              <span class="min-w-0 flex-1">
                <span class="block truncate text-xs text-ink">{e.title}</span>
                <span class="block truncate text-[11px] text-ink-faint">{e.artist}</span>
              </span>
              {#if e.skipped}
                <span class="rounded-full bg-amber-500/10 px-2 py-0.5 text-[10px] text-amber-400">skip</span>
              {/if}
              <span class="font-mono text-[11px] text-ink-dim tabular">
                {e.playedMs > 0 ? `${pct(e.completion)}%` : '—'}
              </span>
            </li>
          {/each}
        </ol>
      {/if}
    </section>

    <section>
      <h2 class="mb-3 text-sm font-medium text-ink">Completion leaderboard</h2>
      {#if stats.topTracks.length === 0}
        <p class="rounded-xl border border-dashed border-line px-4 py-8 text-center text-sm text-ink-faint">
          No playback events yet. Play something.
        </p>
      {:else}
        <ol class="overflow-hidden rounded-xl border border-line bg-surface-1/50">
          {#each stats.topTracks as row, i (row.trackId)}
            <li class="flex items-center gap-3 border-b border-line/40 px-3 py-2 last:border-b-0">
              <span class="w-5 text-right font-mono text-[11px] text-ink-faint tabular">{i + 1}</span>
              <span class="min-w-0 flex-1">
                <span class="block truncate text-xs text-ink">{row.title}</span>
                <span class="block truncate text-[11px] text-ink-faint">{row.artist}</span>
              </span>
              <span class="font-mono text-[11px] text-ink-dim tabular">{pct(row.avgCompletion)}%</span>
              <span class="hidden font-mono text-[11px] text-ink-faint tabular sm:inline">{row.plays} plays</span>
            </li>
          {/each}
        </ol>
      {/if}
    </section>
  {/if}
</div>
