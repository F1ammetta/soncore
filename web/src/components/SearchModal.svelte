<script lang="ts">
  import { onDestroy } from 'svelte'
  import { subsonic, type SearchResults } from '../lib/api'
  import { followLink, router } from '../lib/router.svelte'
  import Cover from './Cover.svelte'
  import Modal from './Modal.svelte'

  let { onclose }: { onclose: () => void } = $props()

  let query = $state('')
  let results = $state<SearchResults>({ songs: [], albums: [], artists: [] })
  let loading = $state(false)
  let error = $state<string | null>(null)
  let active = $state(0)
  let timer: ReturnType<typeof setTimeout> | null = null

  const flat = $derived([
    ...results.songs.map((song) => ({ kind: 'song' as const, id: song.id, label: song.title, meta: song.artist ?? '' })),
    ...results.albums.map((album) => ({ kind: 'album' as const, id: album.id, label: album.name, meta: album.artist ?? '' })),
    ...results.artists.map((artist) => ({ kind: 'artist' as const, id: artist.id, label: artist.name, meta: 'artist' })),
  ])

  const targetFor = (kind: 'song' | 'album' | 'artist', id: string) =>
    kind === 'song' ? `/tracks/${id}` : kind === 'album' ? `/albums/${id}` : `/artists/${id}`

  function search(value: string) {
    query = value
    if (timer) clearTimeout(timer)
    if (!value.trim()) {
      results = { songs: [], albums: [], artists: [] }
      loading = false
      return
    }
    loading = true
    timer = setTimeout(async () => {
      try {
        results = await subsonic.search(value.trim(), { songs: 12, albums: 6, artists: 6 })
        error = null
        active = 0
      } catch (err) {
        error = err instanceof Error ? err.message : 'search failed'
      } finally {
        loading = false
      }
    }, 180)
  }

  function open(item: { kind: 'song' | 'album' | 'artist'; id: string }) {
    onclose()
    router.go(targetFor(item.kind, item.id))
  }

  function onKey(e: KeyboardEvent) {
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      active = Math.min(active + 1, flat.length - 1)
    } else if (e.key === 'ArrowUp') {
      e.preventDefault()
      active = Math.max(active - 1, 0)
    } else if (e.key === 'Enter') {
      const item = flat[active]
      if (item) {
        e.preventDefault()
        open(item)
      }
    }
  }

  onDestroy(() => {
    if (timer) clearTimeout(timer)
  })
</script>

<Modal title="Search" {onclose} size="md">
  <div class="-mx-4 -my-3">
    <div class="border-b border-line px-4 py-3">
      <label class="block">
        <span class="sr-only">Search tracks, albums and artists</span>
        <input
          bind:value={query}
          oninput={(e) => search((e.currentTarget as HTMLInputElement).value)}
          onkeydown={onKey}
          type="search"
          placeholder="Search tracks, albums, artists…"
          autocomplete="off"
          class="w-full rounded-lg border border-line bg-surface-2 px-3 py-2 text-sm text-ink placeholder:text-ink-faint focus:border-accent focus:outline-none"
        />
      </label>
      <p class="mt-2 text-[11px] text-ink-dim">
        {loading ? 'Searching…' : query.trim() ? `${flat.length} results` : 'Type to search the library'}
      </p>
    </div>

    {#if error}
      <p class="px-4 py-3 text-xs text-red-300" role="alert">{error}</p>
    {/if}

    <ul class="max-h-[55vh] overflow-y-auto py-1" role="listbox" aria-label="Search results">
      {#each flat as item, i (item.kind + item.id)}
        <li>
          <a
            href={targetFor(item.kind, item.id)}
            role="option"
            aria-selected={i === active}
            class="flex items-center gap-3 px-4 py-2 text-sm {i === active ? 'bg-surface-2' : ''}"
            onmouseenter={() => (active = i)}
            onclick={(e) => {
              if (followLink(e, targetFor(item.kind, item.id))) onclose()
            }}
          >
            <span class="h-8 w-8 shrink-0 overflow-hidden rounded ring-1 ring-line">
              <Cover id={item.kind === 'song' ? item.id : item.id} size={64} rounded="rounded-none" />
            </span>
            <span class="min-w-0 flex-1">
              <span class="block truncate text-ink">{item.label}</span>
              <span class="block truncate text-[11px] text-ink-dim">{item.meta}</span>
            </span>
            <span class="shrink-0 font-mono text-[10px] uppercase tracking-wider text-ink-faint">{item.kind}</span>
          </a>
        </li>
      {/each}
      {#if query.trim() && !loading && flat.length === 0}
        <li class="px-4 py-8 text-center text-sm text-ink-dim">No matches.</li>
      {/if}
    </ul>

    <div class="flex items-center justify-between border-t border-line px-4 py-2 text-[11px] text-ink-dim">
      <span>↑↓ to move · Enter to open · Esc to close</span>
      <a
        href="/search?q={encodeURIComponent(query)}"
        class="text-accent hover:underline"
        onclick={(e) => {
          if (followLink(e, `/search?q=${encodeURIComponent(query)}`)) onclose()
        }}>See all</a
      >
    </div>
  </div>
</Modal>
