<script lang="ts">
  import { onMount } from 'svelte'
  import { setPageTitle } from '../lib/title.svelte'
  import { subsonic, type SearchResults } from '../lib/api'
  import { followLink, router } from '../lib/router.svelte'
  import Cover from '../components/Cover.svelte'
  import Skeleton from '../components/Skeleton.svelte'
  import TrackList from '../components/TrackList.svelte'

  let q = $state('')
  let results = $state<SearchResults>({ songs: [], albums: [], artists: [] })
  let loading = $state(false)
  let error = $state<string | null>(null)
  let searched = $state(false)

  onMount(() => {
    setPageTitle('Search')
    q = router.query.get('q') ?? ''
    if (q) void search(q)
  })

  async function search(value: string) {
    q = value
    const term = value.trim()
    if (!term) {
      results = { songs: [], albums: [], artists: [] }
      searched = false
      return
    }
    loading = true
    error = null
    try {
      results = await subsonic.search(term, { songs: 50, albums: 24, artists: 24 })
      searched = true
      history.replaceState({}, '', `/search?q=${encodeURIComponent(term)}`)
    } catch (err) {
      error = err instanceof Error ? err.message : 'search failed'
    } finally {
      loading = false
    }
  }

  let debounce: ReturnType<typeof setTimeout> | null = null
  function onInput(value: string) {
    q = value
    if (debounce) clearTimeout(debounce)
    debounce = setTimeout(() => void search(value), 250)
  }
</script>

<div class="mx-auto w-full max-w-6xl px-4 py-6 sm:px-6">
  <h1 id="page-title" tabindex="-1" class="mb-4 text-xl font-semibold tracking-tight text-ink outline-none sm:text-2xl">Search</h1>

  <form
    onsubmit={(e) => {
      e.preventDefault()
      void search(q)
    }}
    class="mb-6"
  >
    <label class="block">
      <span class="sr-only">Search tracks, albums and artists</span>
      <input
        value={q}
        oninput={(e) => onInput((e.currentTarget as HTMLInputElement).value)}
        type="search"
        placeholder="Tracks, albums, artists…"
        class="w-full rounded-xl border border-line bg-surface-1 px-4 py-2.5 text-sm text-ink placeholder:text-ink-faint focus:border-accent focus:outline-none"
      />
    </label>
  </form>

  {#if error}
    <p class="text-sm text-red-300" role="alert">{error}</p>
  {:else if loading}
    <Skeleton rows={8} />
  {:else if !searched}
    <p class="py-10 text-center text-sm text-ink-dim">Search the library by title, artist or album.</p>
  {:else if results.songs.length === 0 && results.albums.length === 0 && results.artists.length === 0}
    <p class="py-10 text-center text-sm text-ink-dim">No matches for “{q}”.</p>
  {:else}
    {#if results.songs.length > 0}
      <section class="mb-8" aria-labelledby="songs-heading">
        <h2 id="songs-heading" class="mb-2 text-sm font-medium text-ink">Tracks</h2>
        <TrackList tracks={results.songs} />
      </section>
    {/if}

    {#if results.albums.length > 0}
      <section class="mb-8" aria-labelledby="albums-heading">
        <h2 id="albums-heading" class="mb-2 text-sm font-medium text-ink">Albums</h2>
        <div class="grid grid-cols-2 gap-3 sm:grid-cols-4 lg:grid-cols-6">
          {#each results.albums as album (album.id)}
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

    {#if results.artists.length > 0}
      <section aria-labelledby="artists-heading">
        <h2 id="artists-heading" class="mb-2 text-sm font-medium text-ink">Artists</h2>
        <div class="grid grid-cols-2 gap-3 sm:grid-cols-4 lg:grid-cols-6">
          {#each results.artists as artist (artist.id)}
            <a
              href="/artists/{artist.id}"
              onclick={(e) => followLink(e, `/artists/${artist.id}`)}
              class="flex items-center gap-3 rounded-xl border border-line bg-surface-1/50 p-2 hover:border-accent/30"
            >
              <span class="h-10 w-10 shrink-0 overflow-hidden rounded-full ring-1 ring-line">
                <Cover id={artist.coverArt} size={120} rounded="rounded-full" />
              </span>
              <span class="min-w-0">
                <span class="block truncate text-xs text-ink">{artist.name}</span>
                <span class="block text-[11px] text-ink-dim">{artist.albumCount} albums</span>
              </span>
            </a>
          {/each}
        </div>
      </section>
    {/if}
  {/if}
</div>
