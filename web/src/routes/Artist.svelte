<script lang="ts">
  import { onMount } from 'svelte'
  import { setPageTitle } from '../lib/title.svelte'
  import { subsonic, type Album, type Artist, type Track } from '../lib/api'
  import { player } from '../lib/player.svelte'
  import { followLink } from '../lib/router.svelte'
  import Cover from '../components/Cover.svelte'
  import Skeleton from '../components/Skeleton.svelte'
  import TrackList from '../components/TrackList.svelte'

  let { id }: { id: string } = $props()

  let artist = $state<(Artist & { albums: Album[] }) | null>(null)
  let topSongs = $state<Track[]>([])
  let loading = $state(true)
  let error = $state<string | null>(null)

  onMount(() => {
    void load()
  })

  async function load() {
    loading = true
    error = null
    try {
      const res = await subsonic.artist(id)
      artist = res.artist
      setPageTitle(artist.name || 'Artist')
      topSongs = await subsonic.topSongs(artist.name, 15).catch(() => [])
    } catch (err) {
      error = err instanceof Error ? err.message : 'could not load the artist'
    } finally {
      loading = false
    }
  }

  function playTop() {
    if (topSongs.length > 0) player.setQueue(topSongs, 0)
  }
</script>

<div class="mx-auto w-full max-w-6xl px-4 py-6 sm:px-6">
  {#if loading}
    <Skeleton rows={6} />
  {:else if error || !artist}
    <div class="rounded-xl border border-red-500/30 bg-red-950/20 px-4 py-3 text-sm text-red-200">
      {error ?? 'Artist not found.'}
      <button type="button" class="ml-2 text-xs underline" onclick={() => void load()}>Retry</button>
    </div>
  {:else}
    <header class="mb-6 flex items-end gap-4">
      <div class="h-24 w-24 shrink-0 overflow-hidden rounded-full ring-1 ring-line sm:h-32 sm:w-32">
        <Cover id={artist.coverArt} size={320} rounded="rounded-full" alt={artist.name} />
      </div>
      <div class="min-w-0">
        <p class="text-[11px] uppercase tracking-wider text-ink-dim">Artist</p>
        <h1 id="page-title" tabindex="-1" class="mt-1 truncate text-2xl font-semibold tracking-tight text-ink outline-none sm:text-3xl">
          {artist.name}
        </h1>
        <p class="mt-1 text-xs text-ink-dim">{artist.albumCount} albums</p>
        {#if topSongs.length > 0}
          <button
            type="button"
            onclick={playTop}
            class="mt-3 rounded-lg bg-accent px-3 py-1.5 text-xs font-medium text-surface-0"
          >Play top songs</button>
        {/if}
      </div>
    </header>

    <h2 class="mb-2 text-sm font-medium text-ink">Albums</h2>
    <div class="grid grid-cols-2 gap-3 sm:grid-cols-4 lg:grid-cols-5">
      {#each artist.albums as album (album.id)}
        <a
          href="/albums/{album.id}"
          onclick={(e) => followLink(e, `/albums/${album.id}`)}
          class="group rounded-xl border border-line bg-surface-1/50 p-2 hover:border-accent/30"
        >
          <span class="mb-2 block aspect-square overflow-hidden rounded-lg bg-surface-2">
            <Cover id={album.coverArt} size={300} />
          </span>
          <span class="block truncate text-xs text-ink group-hover:text-accent">{album.name}</span>
          <span class="block text-[11px] text-ink-dim">{album.year ?? ''}</span>
        </a>
      {/each}
    </div>

    {#if topSongs.length > 0}
      <h2 class="mt-8 mb-2 text-sm font-medium text-ink">Top songs</h2>
      <TrackList tracks={topSongs} showHeader={false} />
    {/if}
  {/if}
</div>
