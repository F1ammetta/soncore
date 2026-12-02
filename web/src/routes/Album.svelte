<script lang="ts">
  import { onMount } from 'svelte'
  import { setPageTitle } from '../lib/title.svelte'
  import { subsonic, type Album, type Track } from '../lib/api'
  import { fmtMs } from '../lib/format'
  import { player } from '../lib/player.svelte'
  import { followLink } from '../lib/router.svelte'
  import { toast } from '../lib/toast.svelte'
  import Cover from '../components/Cover.svelte'
  import Skeleton from '../components/Skeleton.svelte'
  import TrackList from '../components/TrackList.svelte'

  let { id }: { id: string } = $props()

  let album = $state<(Album & { songs: Track[] }) | null>(null)
  let loading = $state(true)
  let error = $state<string | null>(null)

  onMount(() => {
    void load()
  })

  async function load() {
    loading = true
    error = null
    try {
      const res = await subsonic.album(id)
      album = res.album
      setPageTitle(album.name || 'Album')
    } catch (err) {
      error = err instanceof Error ? err.message : 'could not load the album'
    } finally {
      loading = false
    }
  }

  function playAll() {
    if (album && album.songs.length > 0) player.setQueue(album.songs, 0)
  }

  function enqueueAll() {
    if (album) player.enqueueMany(album.songs)
  }

  async function toggleStar() {
    if (!album) return
    try {
      await subsonic.star(album.id, true)
      toast.success('Album added to favourites')
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'could not star the album')
    }
  }
</script>

<div class="mx-auto w-full max-w-6xl px-4 py-6 sm:px-6">
  {#if loading}
    <Skeleton rows={8} />
  {:else if error || !album}
    <div class="rounded-xl border border-red-500/30 bg-red-950/20 px-4 py-3 text-sm text-red-200">
      {error ?? 'Album not found.'}
      <button type="button" class="ml-2 text-xs underline" onclick={() => void load()}>Retry</button>
    </div>
  {:else}
    <header class="mb-6 flex flex-col gap-4 sm:flex-row sm:items-end">
      <div class="h-40 w-40 shrink-0 overflow-hidden rounded-xl shadow-lg ring-1 ring-line sm:h-48 sm:w-48">
        <Cover id={album.coverArt} size={500} rounded="rounded-none" alt="{album.name} cover" />
      </div>
      <div class="min-w-0 flex-1">
        <p class="text-[11px] uppercase tracking-wider text-ink-dim">Album</p>
        <h1 id="page-title" tabindex="-1" class="mt-1 text-2xl font-semibold tracking-tight text-ink outline-none sm:text-3xl">
          {album.name}
        </h1>
        <p class="mt-1 text-sm text-ink-dim">
          {#if album!.artistId}
            <a href="/artists/{album!.artistId}" onclick={(e) => followLink(e, `/artists/${album!.artistId}`)} class="hover:text-ink hover:underline">
              {album!.artist}
            </a>
          {:else}
            {album!.artist}
          {/if}
          {album.year ? ` · ${album.year}` : ''}{album.genre ? ` · ${album.genre}` : ''}
        </p>
        <p class="mt-1 text-xs text-ink-dim">{album.songCount} tracks · {fmtMs(album.durationMs)}</p>
        <div class="mt-4 flex flex-wrap gap-2">
          <button
            type="button"
            onclick={playAll}
            disabled={album.songs.length === 0}
            class="rounded-lg bg-accent px-3 py-1.5 text-xs font-medium text-surface-0 disabled:opacity-40"
          >Play album</button>
          <button
            type="button"
            onclick={enqueueAll}
            disabled={album.songs.length === 0}
            class="rounded-lg border border-line px-3 py-1.5 text-xs text-ink-dim hover:border-accent/40 hover:text-accent disabled:opacity-40"
          >Add to queue</button>
          <button
            type="button"
            onclick={toggleStar}
            class="rounded-lg border border-line px-3 py-1.5 text-xs text-ink-dim hover:border-accent/40 hover:text-accent"
          >Favourite</button>
        </div>
      </div>
    </header>

    <TrackList tracks={album.songs} empty="This album has no tracks on the server." />
  {/if}
</div>
