<script lang="ts">
  import { onMount } from 'svelte'
  import { setPageTitle } from '../lib/title.svelte'
  import {
    api,
    subsonic,
    type Album,
    type Artist,
    type SearchResults,
    type Track,
  } from '../lib/api'
  import { fmtMs } from '../lib/format'
  import { followLink, router } from '../lib/router.svelte'
  import { toast } from '../lib/toast.svelte'
  import Cover from '../components/Cover.svelte'
  import Skeleton from '../components/Skeleton.svelte'
  import TrackList from '../components/TrackList.svelte'

  type Tab = 'tracks' | 'albums' | 'artists' | 'genres' | 'favourites'
  const TABS: { id: Tab; label: string }[] = [
    { id: 'tracks', label: 'Tracks' },
    { id: 'albums', label: 'Albums' },
    { id: 'artists', label: 'Artists' },
    { id: 'genres', label: 'Genres' },
    { id: 'favourites', label: 'Favourites' },
  ]

  const PAGE = 100

  let tab = $state<Tab>('tracks')
  let tracks = $state<Track[]>([])
  let total = $state(0)
  let albums = $state<Album[]>([])
  let artists = $state<Artist[]>([])
  let genres = $state<{ name: string; songCount: number; albumCount: number }[]>([])
  let favourites = $state<SearchResults>({ songs: [], albums: [], artists: [] })
  let loading = $state(true)
  let loadingMore = $state(false)
  let error = $state<string | null>(null)

  let q = $state('')
  let genre = $state('')
  let sort = $state('title')
  let starred = $state(false)

  let searchTimer: ReturnType<typeof setTimeout> | null = null
  let requestToken = 0

  onMount(() => {
    const params = router.query
    const requested = params.get('tab') as Tab | null
    if (requested && TABS.some((t) => t.id === requested)) tab = requested
    genre = params.get('genre') ?? ''
    starred = params.get('starred') === 'true'
    setPageTitle('Library')
    void loadTab()
  })

  async function loadTab() {
    const token = ++requestToken
    loading = true
    error = null
    try {
      if (tab === 'tracks') {
        const res = await api.tracks({ limit: PAGE, offset: 0, q, genre, starred, sort })
        if (token !== requestToken) return
        tracks = res.tracks
        total = res.total
      } else if (tab === 'albums') {
        albums = (await api.albums()).albums
        if (token === requestToken) total = albums.length
      } else if (tab === 'artists') {
        artists = (await api.artists()).artists
        if (token === requestToken) total = artists.length
      } else if (tab === 'genres') {
        genres = await subsonic.genres()
        if (token === requestToken) total = genres.length
      } else {
        favourites = await subsonic.starred()
        if (token === requestToken) total = favourites.songs.length
      }
    } catch (err) {
      if (token === requestToken) error = err instanceof Error ? err.message : 'could not load the library'
    } finally {
      if (token === requestToken) loading = false
    }
  }

  async function loadMore() {
    if (tab !== 'tracks' || loadingMore || tracks.length >= total) return
    loadingMore = true
    try {
      const res = await api.tracks({ limit: PAGE, offset: tracks.length, q, genre, starred, sort })
      tracks = [...tracks, ...res.tracks]
      total = res.total
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'could not load more')
    } finally {
      loadingMore = false
    }
  }

  function selectTab(next: Tab) {
    if (tab === next) return
    tab = next
    router.go(next === 'tracks' ? '/library' : `/library?tab=${next}`, true)
    void loadTab()
  }

  function onSearch(value: string) {
    q = value
    if (searchTimer) clearTimeout(searchTimer)
    searchTimer = setTimeout(() => void loadTab(), 220)
  }

  function clearFilters() {
    q = ''
    genre = ''
    starred = false
    sort = 'title'
    void loadTab()
  }

  const hasFilters = $derived(Boolean(q || genre || starred))
</script>

<div class="mx-auto w-full max-w-6xl px-4 py-6 sm:px-6">
  <header class="mb-5 flex flex-wrap items-end justify-between gap-3">
    <div>
      <h1 id="page-title" tabindex="-1" class="text-xl font-semibold tracking-tight text-ink outline-none sm:text-2xl">
        Library
      </h1>
      <p class="mt-1 text-sm text-ink-dim">
        {total.toLocaleString()} {tab === 'tracks' ? 'tracks' : tab} · telemetry from the analysis pass
      </p>
    </div>
    <div class="flex flex-wrap gap-1 rounded-lg border border-line bg-surface-1/60 p-1" role="tablist" aria-label="Library sections">
      {#each TABS as t (t.id)}
        <button
          type="button"
          role="tab"
          aria-selected={tab === t.id}
          onclick={() => selectTab(t.id)}
          class="rounded-md px-2.5 py-1.5 text-xs transition-colors
            {tab === t.id ? 'bg-accent/15 text-accent' : 'text-ink-dim hover:text-ink'}"
        >
          {t.label}
        </button>
      {/each}
    </div>
  </header>

  {#if tab === 'tracks'}
    <div class="mb-3 flex flex-wrap items-center gap-2">
      <label class="min-w-40 flex-1">
        <span class="sr-only">Search tracks</span>
        <input
          value={q}
          oninput={(e) => onSearch((e.currentTarget as HTMLInputElement).value)}
          type="search"
          placeholder="Filter by title, artist or album…"
          class="w-full rounded-lg border border-line bg-surface-1 px-3 py-1.5 text-sm text-ink placeholder:text-ink-faint focus:border-accent focus:outline-none"
        />
      </label>
      <label class="flex items-center gap-1 text-xs text-ink-dim">
        Sort
        <select
          bind:value={sort}
          onchange={() => void loadTab()}
          class="rounded-lg border border-line bg-surface-1 px-2 py-1.5 text-xs text-ink focus:border-accent focus:outline-none"
        >
          <option value="title">Title</option>
          <option value="artist">Artist</option>
          <option value="album">Album</option>
          <option value="newest">Recently added</option>
          <option value="plays">Most played</option>
          <option value="duration">Longest</option>
        </select>
      </label>
      <label class="flex items-center gap-1 text-xs text-ink-dim">
        <input type="checkbox" bind:checked={starred} onchange={() => void loadTab()} class="accent-current" />
        Favourites
      </label>
      {#if genre}
        <button
          type="button"
          onclick={() => {
            genre = ''
            void loadTab()
          }}
          class="rounded-full bg-accent/10 px-2 py-1 text-[11px] text-accent"
        >genre: {genre} ✕</button>
      {/if}
      {#if hasFilters}
        <button type="button" onclick={clearFilters} class="text-[11px] text-ink-faint hover:text-ink">Clear</button>
      {/if}
    </div>
  {/if}

  {#if error}
    <div class="mb-3 flex items-center gap-3 rounded-lg border border-red-500/30 bg-red-950/20 px-3 py-2 text-xs text-red-200">
      <span class="flex-1">{error}</span>
      <button type="button" class="underline" onclick={() => void loadTab()}>Retry</button>
    </div>
  {/if}

  {#if loading}
    <Skeleton rows={10} />
  {:else if tab === 'tracks'}
    <TrackList {tracks} empty={hasFilters ? 'No tracks match these filters.' : 'The library is empty.'} />
    {#if tracks.length > 0}
      <div class="mt-3 flex flex-col items-center gap-2">
        <p class="text-[11px] text-ink-dim">
          Showing {tracks.length} of {total} · playtime {fmtMs(tracks.reduce((n, t) => n + t.durationMs, 0))}
        </p>
        {#if tracks.length < total}
          <button
            type="button"
            onclick={loadMore}
            disabled={loadingMore}
            class="rounded-lg border border-line px-4 py-1.5 text-xs text-ink-dim hover:border-accent/40 hover:text-accent disabled:opacity-40"
          >{loadingMore ? 'Loading…' : 'Load more'}</button>
        {/if}
      </div>
    {/if}
  {:else if tab === 'albums'}
    <div class="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5">
      {#each albums as album (album.id)}
        <a
          href="/albums/{album.id}"
          onclick={(e) => followLink(e, `/albums/${album.id}`)}
          class="group rounded-xl border border-line bg-surface-1/50 p-2 hover:border-accent/30"
        >
          <span class="mb-2 block aspect-square overflow-hidden rounded-lg bg-surface-2">
            <Cover id={album.coverArt} size={300} />
          </span>
          <span class="block truncate text-xs text-ink group-hover:text-accent">{album.name}</span>
          <span class="block truncate text-[11px] text-ink-dim">
            {album.artist}{album.year ? ` · ${album.year}` : ''}
          </span>
        </a>
      {/each}
    </div>
  {:else if tab === 'artists'}
    <div class="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5">
      {#each artists as artist (artist.id)}
        <a
          href="/artists/{artist.id}"
          onclick={(e) => followLink(e, `/artists/${artist.id}`)}
          class="group flex items-center gap-3 rounded-xl border border-line bg-surface-1/50 p-2 hover:border-accent/30"
        >
          <span class="h-10 w-10 shrink-0 overflow-hidden rounded-full ring-1 ring-line">
            <Cover id={artist.coverArt} size={120} rounded="rounded-full" />
          </span>
          <span class="min-w-0">
            <span class="block truncate text-xs text-ink group-hover:text-accent">{artist.name}</span>
            <span class="block text-[11px] text-ink-dim">{artist.albumCount} albums</span>
          </span>
        </a>
      {/each}
    </div>
  {:else if tab === 'genres'}
    <div class="flex flex-wrap gap-2">
      {#each genres as g (g.name)}
        <button
          type="button"
          onclick={() => {
            tab = 'tracks'
            genre = g.name
            void loadTab()
          }}
          class="rounded-full border border-line bg-surface-1/60 px-3 py-1.5 text-xs text-ink-dim hover:border-accent/40 hover:text-accent"
        >
          {g.name} <span class="text-ink-faint">· {g.songCount}</span>
        </button>
      {/each}
    </div>
  {:else}
    <TrackList tracks={favourites.songs} empty="No favourites yet — star a track from its menu." />
    {#if favourites.albums.length > 0}
      <h2 class="mt-6 mb-2 text-sm font-medium text-ink">Favourite albums</h2>
      <div class="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5">
        {#each favourites.albums as album (album.id)}
          <a
            href="/albums/{album.id}"
            onclick={(e) => followLink(e, `/albums/${album.id}`)}
            class="group rounded-xl border border-line bg-surface-1/50 p-2 hover:border-accent/30"
          >
            <span class="mb-2 block aspect-square overflow-hidden rounded-lg bg-surface-2">
              <Cover id={album.coverArt} size={300} />
            </span>
            <span class="block truncate text-xs text-ink group-hover:text-accent">{album.name}</span>
          </a>
        {/each}
      </div>
    {/if}
  {/if}
</div>
