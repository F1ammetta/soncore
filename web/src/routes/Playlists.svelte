<script lang="ts">
  import { onMount } from 'svelte'
  import { setPageTitle } from '../lib/title.svelte'
  import { subsonic, type Playlist } from '../lib/api'
  import { fmtMs } from '../lib/format'
  import { followLink, router } from '../lib/router.svelte'
  import { toast } from '../lib/toast.svelte'
  import Cover from '../components/Cover.svelte'
  import Skeleton from '../components/Skeleton.svelte'

  let playlists = $state<Playlist[]>([])
  let loading = $state(true)
  let error = $state<string | null>(null)
  let newName = $state('')
  let creating = $state(false)

  onMount(() => {
    setPageTitle('Playlists')
    void load()
  })

  async function load() {
    loading = true
    error = null
    try {
      playlists = await subsonic.playlists()
    } catch (err) {
      error = err instanceof Error ? err.message : 'could not load playlists'
    } finally {
      loading = false
    }
  }

  async function create() {
    const name = newName.trim()
    if (!name || creating) return
    creating = true
    try {
      const playlist = await subsonic.createPlaylist(name)
      newName = ''
      toast.success('Playlist created')
      router.go(`/playlists/${playlist.id}`)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'could not create the playlist')
    } finally {
      creating = false
    }
  }
</script>

<div class="mx-auto w-full max-w-6xl px-4 py-6 sm:px-6">
  <header class="mb-5 flex flex-wrap items-end justify-between gap-3">
    <div>
      <h1 id="page-title" tabindex="-1" class="text-xl font-semibold tracking-tight text-ink outline-none sm:text-2xl">Playlists</h1>
      <p class="mt-1 text-sm text-ink-dim">Your playlists and the server's self-maintaining ones.</p>
    </div>
    <form
      onsubmit={(e) => {
        e.preventDefault()
        void create()
      }}
      class="flex items-center gap-2"
    >
      <label>
        <span class="sr-only">New playlist name</span>
        <input
          bind:value={newName}
          placeholder="New playlist"
          class="rounded-lg border border-line bg-surface-1 px-3 py-1.5 text-sm text-ink placeholder:text-ink-faint focus:border-accent focus:outline-none"
        />
      </label>
      <button
        type="submit"
        disabled={creating || !newName.trim()}
        class="rounded-lg bg-accent px-3 py-1.5 text-xs font-medium text-surface-0 disabled:opacity-40"
      >{creating ? 'Creating…' : 'Create'}</button>
    </form>
  </header>

  {#if error}
    <div class="mb-3 flex items-center gap-3 rounded-lg border border-red-500/30 bg-red-950/20 px-3 py-2 text-xs text-red-200">
      <span class="flex-1">{error}</span>
      <button type="button" class="underline" onclick={() => void load()}>Retry</button>
    </div>
  {/if}

  {#if loading}
    <Skeleton rows={6} />
  {:else if playlists.length === 0}
    <p class="py-10 text-center text-sm text-ink-dim">No playlists yet. Create one above, or publish a smart mix.</p>
  {:else}
    <div class="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5">
      {#each playlists as playlist (playlist.id)}
        <a
          href="/playlists/{playlist.id}"
          onclick={(e) => followLink(e, `/playlists/${playlist.id}`)}
          class="group rounded-xl border border-line bg-surface-1/50 p-2 hover:border-accent/30"
        >
          <span class="mb-2 block aspect-square overflow-hidden rounded-lg bg-surface-2">
            <Cover id={playlist.coverArt} size={400} />
          </span>
          <span class="block truncate text-xs text-ink group-hover:text-accent">{playlist.name}</span>
          <span class="block truncate text-[11px] text-ink-dim">
            {playlist.songCount} tracks{playlist.readonly ? ' · auto' : ''}
          </span>
          <span class="block truncate text-[11px] text-ink-dim">{fmtMs(playlist.durationMs)}</span>
        </a>
      {/each}
    </div>
  {/if}
</div>
