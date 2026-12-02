<script lang="ts">
  import { api, coverUrl, type Album, type Artist, type Track } from '../lib/api'
  import { fmtMs } from '../lib/format'
  import { player } from '../lib/player.svelte'
  import TrackTable from '../components/TrackTable.svelte'

  type Tab = 'tracks' | 'albums' | 'artists'

  let tab = $state<Tab>('tracks')
  let tracks = $state<Track[]>([])
  let albums = $state<Album[]>([])
  let artists = $state<Artist[]>([])
  let total = $state(0)
  let loading = $state(true)
  let error = $state<string | null>(null)

  async function load(wanted: Tab) {
    if (wanted === 'tracks' && tracks.length > 0) return
    if (wanted === 'albums' && albums.length > 0) return
    if (wanted === 'artists' && artists.length > 0) return

    loading = true
    error = null
    try {
      if (wanted === 'tracks') {
        const res = await api.tracks(500)
        tracks = res.tracks
        total = res.total
      } else if (wanted === 'albums') {
        albums = (await api.albums()).albums
      } else {
        artists = (await api.artists()).artists
      }
    } catch (err) {
      error = err instanceof Error ? err.message : 'could not load the library'
    } finally {
      loading = false
    }
  }

  function selectTab(next: Tab) {
    tab = next
    void load(next)
  }

  $effect(() => {
    void load('tracks')
  })

  const tabs: { id: Tab; label: string }[] = [
    { id: 'tracks', label: 'Tracks' },
    { id: 'albums', label: 'Albums' },
    { id: 'artists', label: 'Artists' },
  ]
</script>

<div class="mx-auto max-w-6xl px-4 py-6 sm:px-6">
  <header class="mb-5 flex flex-wrap items-end justify-between gap-3">
    <div>
      <h1 class="text-2xl font-semibold tracking-tight text-ink">Library</h1>
      <p class="mt-1 text-sm text-ink-dim">
        {total || tracks.length} tracks · telemetry from the analysis pass
      </p>
    </div>
    <div class="flex gap-1 rounded-lg border border-line bg-surface-1/60 p-1">
      {#each tabs as t (t.id)}
        <button
          type="button"
          onclick={() => selectTab(t.id)}
          class="rounded-md px-3 py-1.5 text-xs transition-colors
            {tab === t.id ? 'bg-accent/15 text-accent' : 'text-ink-dim hover:text-ink'}"
        >
          {t.label}
        </button>
      {/each}
    </div>
  </header>

  {#if error}
    <p class="mb-3 text-xs text-red-400">{error}</p>
  {/if}

  {#if loading && tracks.length === 0 && albums.length === 0 && artists.length === 0}
    <p class="py-10 text-center text-sm text-ink-faint">Loading…</p>
  {:else if tab === 'tracks'}
    <TrackTable {tracks} />
  {:else if tab === 'albums'}
    <div class="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4">
      {#each albums as album (album.id)}
        <button
          type="button"
          class="group rounded-xl border border-line bg-surface-1/50 p-2 text-left hover:border-accent/30"
        >
          <div class="mb-2 aspect-square overflow-hidden rounded-lg bg-surface-2">
            {#if coverUrl(album.id, 300)}
              <img
                src={coverUrl(album.id, 300)}
                alt=""
                class="h-full w-full object-cover transition-transform duration-300 group-hover:scale-[1.03]"
                loading="lazy"
              />
            {/if}
          </div>
          <p class="truncate text-xs text-ink">{album.name}</p>
          <p class="truncate text-[11px] text-ink-faint">
            {album.artist}{album.year ? ` · ${album.year}` : ''}
          </p>
        </button>
      {/each}
    </div>
  {:else}
    <div class="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-3">
      {#each artists as artist (artist.id)}
        <div class="flex items-center justify-between rounded-lg border border-line bg-surface-1/50 px-3 py-2">
          <span class="truncate text-sm text-ink">{artist.name}</span>
          <span class="font-mono text-[11px] text-ink-faint tabular">{artist.albumCount}</span>
        </div>
      {/each}
    </div>
  {/if}

  {#if tab === 'tracks' && tracks.length > 0}
    <p class="mt-3 text-center text-[11px] text-ink-faint">
      Showing {tracks.length} of {total} · total playtime {fmtMs(tracks.reduce((n, t) => n + t.durationMs, 0))}
    </p>
  {/if}
</div>
