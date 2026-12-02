<script lang="ts">
  import { onMount } from 'svelte'
  import { setPageTitle } from '../lib/title.svelte'
  import { api, subsonic, type AnalysisResponse, type Track } from '../lib/api'
  import { fmtMs, fmtQuality } from '../lib/format'
  import { player } from '../lib/player.svelte'
  import { followLink } from '../lib/router.svelte'
  import { toast } from '../lib/toast.svelte'
  import Cover from '../components/Cover.svelte'
  import Skeleton from '../components/Skeleton.svelte'
  import TrackList from '../components/TrackList.svelte'

  let { id }: { id: string } = $props()

  let data = $state<AnalysisResponse | null>(null)
  let similar = $state<Track[]>([])
  let lyrics = $state<string | null>(null)
  let loading = $state(true)
  let error = $state<string | null>(null)
  let busy = $state(false)

  onMount(() => {
    void load()
  })

  async function load() {
    loading = true
    error = null
    try {
      data = await api.trackAnalysis(id)
      setPageTitle(data.track.title || 'Track')
      similar = await subsonic.similarSongs(data.track.id, 8).catch(() => [])
      void subsonic
        .lyrics(data.track.id)
        .then((doc) => {
          const text = (doc?.line ?? []).map((l) => l.value).filter(Boolean)
          lyrics = text.length > 0 ? text.slice(0, 12).join('\n') : null
        })
        .catch(() => (lyrics = null))
    } catch (err) {
      error = err instanceof Error ? err.message : 'could not load the track'
    } finally {
      loading = false
    }
  }

  async function reanalyze() {
    if (!data) return
    busy = true
    try {
      await api.reanalyze(data.track.id)
      toast.success('Queued for re-analysis')
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'could not queue the track')
    } finally {
      busy = false
    }
  }

  const features = $derived(data?.features)
  const rows = $derived(
    [
      ['Tempo', features?.bpm ? `${Math.round(features.bpm)} BPM` : null],
      ['Key', features?.key ?? null],
      ['Loudness', features?.lufs != null ? `${features.lufs.toFixed(1)} LUFS` : null],
      ['Dynamic range', features?.dynamicRange != null ? features.dynamicRange.toFixed(1) : null],
      ['Energy', features?.energy != null ? features.energy.toFixed(3) : null],
      ['Brightness', features?.brightness != null ? features.brightness.toFixed(3) : null],
      ['Acousticness', features?.acousticness != null ? features.acousticness.toFixed(3) : null],
      ['Vocal presence', features?.vocalPresence != null ? features.vocalPresence.toFixed(3) : null],
    ].filter((row): row is [string, string] => Boolean(row[1])),
  )
</script>

<div class="mx-auto w-full max-w-6xl px-4 py-6 sm:px-6">
  {#if loading}
    <Skeleton rows={6} />
  {:else if error || !data}
    <div class="rounded-xl border border-red-500/30 bg-red-950/20 px-4 py-3 text-sm text-red-200">
      {error ?? 'Track not found.'}
      <button type="button" class="ml-2 text-xs underline" onclick={() => void load()}>Retry</button>
    </div>
  {:else}
    <header class="mb-6 flex flex-col gap-4 sm:flex-row sm:items-end">
      <div class="h-36 w-36 shrink-0 overflow-hidden rounded-xl ring-1 ring-line sm:h-44 sm:w-44">
        <Cover id={data.track.albumId} size={480} rounded="rounded-none" alt="{data.track.title} cover" />
      </div>
      <div class="min-w-0 flex-1">
        <p class="text-[11px] uppercase tracking-wider text-ink-dim">Track</p>
        <h1 id="page-title" tabindex="-1" class="mt-1 text-2xl font-semibold tracking-tight text-ink outline-none sm:text-3xl">
          {data.track.title}
        </h1>
        <p class="mt-1 text-sm text-ink-dim">
          {#if data!.track.artistId}
            <a href="/artists/{data!.track.artistId}" onclick={(e) => followLink(e, `/artists/${data!.track.artistId}`)} class="hover:text-ink hover:underline">
              {data.track.artist}
            </a>
          {:else}
            {data.track.artist}
          {/if}
          {#if data!.track.albumId}
            <span class="text-line"> · </span>
            <a href="/albums/{data!.track.albumId}" onclick={(e) => followLink(e, `/albums/${data!.track.albumId}`)} class="hover:text-ink hover:underline">
              {data.track.album}
            </a>
          {/if}
        </p>
        <p class="mt-1 text-xs text-ink-dim">
          {fmtMs(data.track.durationMs)} · {fmtQuality(data.track)}
          {data.track.genre ? ` · ${data.track.genre}` : ''}
        </p>
        <div class="mt-4 flex flex-wrap gap-2">
          <button
            type="button"
            onclick={() => player.playTrack(data!.track, similar.length ? [data!.track, ...similar] : undefined)}
            class="rounded-lg bg-accent px-3 py-1.5 text-xs font-medium text-surface-0"
          >Play</button>
          <button
            type="button"
            onclick={() => player.playNext(data!.track)}
            class="rounded-lg border border-line px-3 py-1.5 text-xs text-ink-dim hover:border-accent/40 hover:text-accent"
          >Play next</button>
          <button
            type="button"
            onclick={() => player.enqueue(data!.track)}
            class="rounded-lg border border-line px-3 py-1.5 text-xs text-ink-dim hover:border-accent/40 hover:text-accent"
          >Add to queue</button>
          <button
            type="button"
            onclick={reanalyze}
            disabled={busy}
            class="rounded-lg border border-line px-3 py-1.5 text-xs text-ink-dim hover:border-accent/40 hover:text-accent disabled:opacity-40"
          >{busy ? 'Queuing…' : 'Re-analyse'}</button>
        </div>
      </div>
    </header>

    <div class="grid gap-6 lg:grid-cols-2">
      <section aria-labelledby="analysis-heading">
        <h2 id="analysis-heading" class="mb-2 text-sm font-medium text-ink">Analysis</h2>
        {#if rows.length > 0}
          <dl class="grid grid-cols-2 gap-x-4 gap-y-2 rounded-xl border border-line bg-surface-1/60 p-4 text-sm sm:grid-cols-3">
            {#each rows as [label, value] (label)}
              <div>
                <dt class="text-[11px] uppercase tracking-wider text-ink-dim">{label}</dt>
                <dd class="font-mono text-xs text-ink tabular">{value}</dd>
              </div>
            {/each}
          </dl>
          {#if data.components && data.components.length > 0}
            <div class="mt-3 rounded-xl border border-line bg-surface-1/60 p-4">
              <p class="mb-2 text-[11px] uppercase tracking-wider text-ink-dim">Similarity components</p>
              <div class="space-y-1.5">
                {#each data.components as component (component.name)}
                  <div class="flex items-center gap-2">
                    <span class="w-28 shrink-0 truncate text-[11px] text-ink-dim">{component.name}</span>
                    <div class="h-1.5 flex-1 overflow-hidden rounded-full bg-surface-2">
                      <div
                        class="h-full rounded-full bg-accent/70"
                        style="width: {Math.round(Math.max(0, Math.min(1, component.value)) * 100)}%"
                      ></div>
                    </div>
                    <span class="w-10 text-right font-mono text-[10px] text-ink-dim tabular">{component.value.toFixed(2)}</span>
                  </div>
                {/each}
              </div>
            </div>
          {/if}
          {#if data.space}
            <p class="mt-2 text-[11px] text-ink-dim">Neighbour space: {data.space}</p>
          {/if}
        {:else}
          <p class="rounded-xl border border-dashed border-line px-4 py-6 text-center text-sm text-ink-dim">
            This track has not been analysed yet.
          </p>
        {/if}

        {#if lyrics}
          <h2 class="mt-6 mb-2 text-sm font-medium text-ink">Lyrics</h2>
          <pre class="max-h-64 overflow-y-auto whitespace-pre-wrap rounded-xl border border-line bg-surface-1/60 p-4 text-xs leading-relaxed text-ink-dim">{lyrics}</pre>
        {/if}
      </section>

      <section aria-labelledby="neighbours-heading">
        <h2 id="neighbours-heading" class="mb-2 text-sm font-medium text-ink">Neighbours</h2>
        {#if data.neighbours && data.neighbours.length > 0}
          <ol class="space-y-1">
            {#each data.neighbours as hit (hit.track.id)}
              <li>
                <a
                  href="/tracks/{hit.track.id}"
                  onclick={(e) => followLink(e, `/tracks/${hit.track.id}`)}
                  class="flex items-center gap-2 rounded-lg px-2 py-1.5 text-xs hover:bg-surface-2/70"
                >
                  <span class="h-8 w-8 shrink-0 overflow-hidden rounded ring-1 ring-line">
                    <Cover id={hit.track.albumId} size={64} rounded="rounded-none" />
                  </span>
                  <span class="min-w-0 flex-1">
                    <span class="block truncate text-ink">{hit.track.title}</span>
                    <span class="block truncate text-[11px] text-ink-dim">{hit.track.artist}</span>
                  </span>
                  <span class="font-mono text-[10px] text-ink-dim tabular">{hit.similarity.toFixed(3)}</span>
                </a>
              </li>
            {/each}
          </ol>
        {:else if similar.length > 0}
          <TrackList tracks={similar} showHeader={false} />
        {:else}
          <p class="rounded-xl border border-dashed border-line px-4 py-6 text-center text-sm text-ink-dim">
            No neighbours yet — similarity needs analysis.
          </p>
        {/if}
      </section>
    </div>
  {/if}
</div>
