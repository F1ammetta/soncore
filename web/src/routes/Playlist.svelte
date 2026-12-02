<script lang="ts">
  import { onMount } from 'svelte'
  import { setPageTitle } from '../lib/title.svelte'
  import { api, subsonic, type Playlist } from '../lib/api'
  import { fmtMs } from '../lib/format'
  import { player } from '../lib/player.svelte'
  import { followLink, router } from '../lib/router.svelte'
  import { toast } from '../lib/toast.svelte'
  import Cover from '../components/Cover.svelte'
  import Modal from '../components/Modal.svelte'
  import Skeleton from '../components/Skeleton.svelte'
  import TrackList from '../components/TrackList.svelte'

  let { id }: { id: string } = $props()

  let playlist = $state<Playlist | null>(null)
  let loading = $state(true)
  let error = $state<string | null>(null)
  let busy = $state(false)
  let renaming = $state(false)
  let newName = $state('')
  let confirmingDelete = $state(false)
  let fileInput = $state<HTMLInputElement | null>(null)

  onMount(() => {
    void load()
  })

  async function load() {
    loading = true
    error = null
    try {
      playlist = await subsonic.playlist(id)
      setPageTitle(playlist.name || 'Playlist')
      newName = playlist.name
    } catch (err) {
      error = err instanceof Error ? err.message : 'could not load the playlist'
    } finally {
      loading = false
    }
  }

  function playAll() {
    if (playlist && playlist.entries.length > 0) player.setQueue(playlist.entries, 0)
  }

  async function rename() {
    if (!playlist || !newName.trim()) return
    busy = true
    try {
      await subsonic.updatePlaylist(playlist.id, { name: newName.trim() })
      renaming = false
      await load()
      toast.success('Playlist renamed')
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'could not rename')
    } finally {
      busy = false
    }
  }

  async function removeAt(index: number) {
    if (!playlist) return
    busy = true
    try {
      await subsonic.updatePlaylist(playlist.id, { removeIndices: [index] })
      await load()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'could not remove the track')
    } finally {
      busy = false
    }
  }

  async function move(from: number, to: number) {
    if (!playlist) return
    const ids = playlist.entries.map((t) => t.id)
    const [item] = ids.splice(from, 1)
    ids.splice(to, 0, item)
    busy = true
    try {
      // updatePlaylist removes the listed indices first, then appends the
      // supplied ids in order, so a full rewrite is a move.
      await subsonic.updatePlaylist(playlist.id, {
        removeIndices: playlist.entries.map((_, i) => i),
        add: ids,
      })
      await load()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'could not reorder')
    } finally {
      busy = false
    }
  }

  async function uploadCover(file: File) {
    if (!playlist) return
    busy = true
    try {
      await api.uploadPlaylistCover(playlist.id, file)
      await load()
      toast.success('Cover updated')
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'could not upload the cover')
    } finally {
      busy = false
      if (fileInput) fileInput.value = ''
    }
  }

  async function resetCover() {
    if (!playlist) return
    busy = true
    try {
      await api.removePlaylistCover(playlist.id)
      await load()
      toast.success('Back to the composed cover')
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'could not reset the cover')
    } finally {
      busy = false
    }
  }

  async function destroy() {
    if (!playlist) return
    busy = true
    try {
      await subsonic.deletePlaylist(playlist.id)
      toast.success('Playlist deleted')
      router.go('/playlists')
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'could not delete the playlist')
    } finally {
      busy = false
    }
  }
</script>

<div class="mx-auto w-full max-w-6xl px-4 py-6 sm:px-6">
  {#if loading}
    <Skeleton rows={8} />
  {:else if error || !playlist}
    <div class="rounded-xl border border-red-500/30 bg-red-950/20 px-4 py-3 text-sm text-red-200">
      {error ?? 'Playlist not found.'}
      <button type="button" class="ml-2 text-xs underline" onclick={() => void load()}>Retry</button>
    </div>
  {:else}
    <header class="mb-6 flex flex-col gap-4 sm:flex-row sm:items-end">
      <div class="group relative h-40 w-40 shrink-0 overflow-hidden rounded-xl ring-1 ring-line sm:h-48 sm:w-48">
        <Cover id={playlist.coverArt} size={500} rounded="rounded-none" alt="{playlist.name} cover" />
        {#if !playlist.readonly}
          <div class="absolute inset-x-0 bottom-0 flex justify-center gap-1 bg-black/60 p-1.5 opacity-0 transition-opacity group-hover:opacity-100 focus-within:opacity-100">
            <label class="cursor-pointer rounded px-2 py-1 text-[10px] text-white hover:bg-white/10">
              Change
              <input
                bind:this={fileInput}
                type="file"
                accept="image/*"
                class="sr-only"
                onchange={(e) => {
                  const file = (e.currentTarget as HTMLInputElement).files?.[0]
                  if (file) void uploadCover(file)
                }}
              />
            </label>
            <button
              type="button"
              onclick={resetCover}
              class="rounded px-2 py-1 text-[10px] text-white hover:bg-white/10"
            >Reset</button>
          </div>
        {/if}
      </div>

      <div class="min-w-0 flex-1">
        <p class="text-[11px] uppercase tracking-wider text-ink-dim">
          {playlist.readonly ? 'Generated playlist' : 'Playlist'}
        </p>
        <h1 id="page-title" tabindex="-1" class="mt-1 truncate text-2xl font-semibold tracking-tight text-ink outline-none sm:text-3xl">
          {playlist.name}
        </h1>
        <p class="mt-1 text-sm text-ink-dim">
          {playlist.owner}{playlist.songCount ? ` · ${playlist.songCount} tracks` : ''} · {fmtMs(playlist.durationMs)}
        </p>
        {#if playlist.comment}
          <p class="mt-1 max-w-2xl text-xs leading-relaxed text-ink-dim">{playlist.comment}</p>
        {/if}

        <div class="mt-4 flex flex-wrap gap-2">
          <button
            type="button"
            onclick={playAll}
            disabled={playlist.entries.length === 0}
            class="rounded-lg bg-accent px-3 py-1.5 text-xs font-medium text-surface-0 disabled:opacity-40"
          >Play all</button>
          <button
            type="button"
            onclick={() => playlist && player.enqueueMany(playlist.entries)}
            disabled={playlist.entries.length === 0}
            class="rounded-lg border border-line px-3 py-1.5 text-xs text-ink-dim hover:border-accent/40 hover:text-accent disabled:opacity-40"
          >Add to queue</button>
          {#if !playlist.readonly}
            <button
              type="button"
              onclick={() => (renaming = true)}
              class="rounded-lg border border-line px-3 py-1.5 text-xs text-ink-dim hover:border-accent/40 hover:text-accent"
            >Rename</button>
            <button
              type="button"
              onclick={() => (confirmingDelete = true)}
              class="rounded-lg border border-line px-3 py-1.5 text-xs text-red-300 hover:border-red-500/40"
            >Delete</button>
          {:else}
            <a
              href="/mixes"
              onclick={(e) => followLink(e, '/mixes')}
              class="rounded-lg border border-line px-3 py-1.5 text-xs text-ink-dim hover:border-accent/40 hover:text-accent"
            >Manage mixes</a>
          {/if}
        </div>
      </div>
    </header>

    <TrackList
      tracks={playlist.entries}
      onRemove={playlist.readonly ? undefined : removeAt}
      onMove={playlist.readonly ? undefined : move}
      empty="This playlist is empty. Add tracks from the library or a track menu."
    />
  {/if}
</div>

{#if renaming && playlist}
  <Modal title="Rename playlist" onclose={() => (renaming = false)} size="sm">
    <form
      onsubmit={(e) => {
        e.preventDefault()
        void rename()
      }}
      class="space-y-3"
    >
      <label class="block">
        <span class="mb-1 block text-xs text-ink-dim">Name</span>
        <input
          bind:value={newName}
          class="w-full rounded-lg border border-line bg-surface-2 px-3 py-2 text-sm text-ink focus:border-accent focus:outline-none"
        />
      </label>
      <div class="flex justify-end gap-2">
        <button type="button" onclick={() => (renaming = false)} class="rounded-lg px-3 py-1.5 text-xs text-ink-dim">Cancel</button>
        <button
          type="submit"
          disabled={busy || !newName.trim()}
          class="rounded-lg bg-accent px-3 py-1.5 text-xs font-medium text-surface-0 disabled:opacity-40"
        >Save</button>
      </div>
    </form>
  </Modal>
{/if}

{#if confirmingDelete && playlist}
  <Modal title="Delete playlist" onclose={() => (confirmingDelete = false)} size="sm">
    <p class="text-sm text-ink-dim">
      Delete “{playlist.name}”? The tracks stay in the library; only the playlist is removed.
    </p>
    <div class="mt-4 flex justify-end gap-2">
      <button type="button" onclick={() => (confirmingDelete = false)} class="rounded-lg px-3 py-1.5 text-xs text-ink-dim">Cancel</button>
      <button
        type="button"
        onclick={destroy}
        disabled={busy}
        class="rounded-lg bg-red-600/80 px-3 py-1.5 text-xs font-medium text-white disabled:opacity-40"
      >Delete</button>
    </div>
  </Modal>
{/if}
