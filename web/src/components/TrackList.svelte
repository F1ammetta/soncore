<script lang="ts">
  import { subsonic, type MixStep, type Track } from '../lib/api'
  import { fmtMs, fmtQuality } from '../lib/format'
  import { player } from '../lib/player.svelte'
  import { followLink } from '../lib/router.svelte'
  import { toast } from '../lib/toast.svelte'
  import Cover from './Cover.svelte'
  import Telemetry from './Telemetry.svelte'

  let {
    tracks,
    steps = null,
    showHeader = true,
    onRemove = undefined,
    onMove = undefined,
    empty = 'Nothing here yet.',
  }: {
    tracks: Track[]
    steps?: MixStep[] | null
    showHeader?: boolean
    onRemove?: (index: number) => void
    onMove?: (from: number, to: number) => void
    empty?: string
  } = $props()

  let menuFor = $state<number | null>(null)
  let stars = $state<Record<string, boolean>>({})
  let ratings = $state<Record<string, number>>({})

  const starred = (track: Track) => stars[track.id] ?? !!track.starredAt
  // Subsonic payloads carry no acoustic features; the column would be empty.
  const hasTelemetry = $derived(tracks.some((t) => Boolean(t.bpm || t.key)))
  const rating = (track: Track) => ratings[track.id] ?? track.rating

  function play(track: Track) {
    player.playTrack(track, tracks)
  }

  function stepFor(id: string): MixStep | null {
    return steps?.find((s) => s.track.id === id) ?? null
  }

  async function toggleStar(track: Track) {
    const next = !starred(track)
    stars = { ...stars, [track.id]: next }
    try {
      await subsonic.star(track.id, next)
    } catch (err) {
      stars = { ...stars, [track.id]: !next }
      toast.error(err instanceof Error ? err.message : 'could not update the favourite')
    }
  }

  async function rate(track: Track, value: number) {
    const next = rating(track) === value ? 0 : value
    ratings = { ...ratings, [track.id]: next }
    menuFor = null
    try {
      await subsonic.rate(track.id, next)
    } catch (err) {
      ratings = { ...ratings, [track.id]: rating(track) }
      toast.error(err instanceof Error ? err.message : 'could not save the rating')
    }
  }

  function closeMenus() {
    menuFor = null
  }

  function menuKey(e: KeyboardEvent, index: number) {
    if (e.key === 'Escape') {
      e.stopPropagation()
      menuFor = null
      ;(e.currentTarget as HTMLElement).closest('li')?.querySelector<HTMLElement>('[data-menu-button]')?.focus()
    }
  }
</script>

<svelte:window onpointerdown={() => (menuFor = null)} />

<div class="overflow-hidden rounded-xl border border-line bg-surface-1/60">
  {#if showHeader}
    <div
      class="grid grid-cols-[2rem_auto_1fr_auto] items-center gap-3 border-b border-line/70 px-3 py-2 text-[11px] uppercase tracking-wider text-ink-faint sm:grid-cols-[2rem_1fr_6.5rem_auto_auto]"
    >
      <span aria-hidden="true">#</span>
      <span class="hidden sm:block">Title</span>
      <span class="sm:hidden">Title</span>
      {#if hasTelemetry}<span class="hidden sm:block">Acoustic</span>{/if}
      <span class="text-right">Time</span>
      <span class="w-14" aria-hidden="true"></span>
    </div>
  {/if}

  <ul role="list">
    {#each tracks as track, i (track.id + ':' + i)}
      {@const active = player.current?.id === track.id}
      {@const step = stepFor(track.id)}
      <li
        class="relative grid grid-cols-[2rem_auto_1fr_auto] items-center gap-3 border-b border-line/40 px-3 py-2 last:border-b-0 hover:bg-surface-2/60 sm:grid-cols-[2rem_1fr_6.5rem_auto_auto]
          {active ? 'bg-accent/5' : ''}"
      >
        <button
          type="button"
          onclick={() => play(track)}
          class="grid h-7 w-7 place-items-center rounded font-mono text-xs text-ink-faint hover:text-accent focus-visible:outline-2 focus-visible:outline-accent"
          aria-label="Play {track.title}"
        >
          {#if active && player.playing}
            <span class="flex items-end gap-[2px]" aria-hidden="true">
              <span class="h-3 w-[2px] animate-pulse bg-accent"></span>
              <span class="h-2 w-[2px] animate-pulse bg-accent [animation-delay:120ms]"></span>
              <span class="h-4 w-[2px] animate-pulse bg-accent [animation-delay:240ms]"></span>
            </span>
          {:else}
            <span class="tabular group-hover:hidden">{i + 1}</span>
            <svg viewBox="0 0 16 16" class="h-3.5 w-3.5" fill="currentColor" aria-hidden="true">
              <path d="M4 2.5v11l9-5.5-9-5.5Z" />
            </svg>
          {/if}
        </button>

        <div class="flex min-w-0 items-center gap-2.5">
          <div class="h-10 w-10 shrink-0 overflow-hidden rounded ring-1 ring-line sm:hidden">
            <Cover id={track.albumId} size={80} rounded="rounded-none" />
          </div>
          <div class="min-w-0 flex-1">
          <button
            type="button"
            onclick={() => play(track)}
            class="block max-w-full truncate text-left text-sm {active ? 'text-accent' : 'text-ink'} hover:underline"
          >
            {track.title}
          </button>
          <div class="truncate text-xs text-ink-dim">
            {#if track.artistId}
              <a
                href="/artists/{track.artistId}"
                class="hover:text-ink hover:underline"
                onclick={(e) => followLink(e, `/artists/${track.artistId}`)}>{track.artist ?? 'Unknown artist'}</a
              >
            {:else}
              <span>{track.artist ?? 'Unknown artist'}</span>
            {/if}
            {#if track.album && track.albumId}
              <span class="text-line"> · </span>
              <a
                href="/albums/{track.albumId}"
                class="hover:text-ink hover:underline"
                onclick={(e) => followLink(e, `/albums/${track.albumId}`)}>{track.album}</a
              >
            {/if}
          </div>
          {#if step}
            <div class="mt-1 flex items-center gap-2 text-[11px] text-ink-faint">
              <span class="font-mono">rel {Math.round(step.relevance * 100)}%</span>
              <span aria-hidden="true" class="text-line">|</span>
              <span class="font-mono">
                {step.keyRelation ?? 'unknown'}{#if step.bpmDelta}
                  ({step.bpmDelta > 0 ? '+' : ''}{Math.round(step.bpmDelta)} BPM)
                {/if}
              </span>
            </div>
          {/if}
          </div>
        </div>

        {#if hasTelemetry}
          <div class="hidden sm:block"><Telemetry {track} /></div>
        {/if}

        <div class="justify-self-end text-right font-mono text-[11px] text-ink-dim tabular">
          <div class="hidden md:block">{fmtQuality(track)}</div>
          <div>{fmtMs(track.durationMs)}</div>
        </div>

        <div class="flex w-14 items-center justify-end gap-0.5">
          <button
            type="button"
            onclick={() => toggleStar(track)}
            class="rounded p-1.5 {starred(track) ? 'text-accent' : 'text-ink-faint hover:text-ink'}"
            title={starred(track) ? 'Remove from favourites' : 'Add to favourites'}
            aria-pressed={starred(track)}
            aria-label={starred(track) ? 'Remove from favourites' : 'Add to favourites'}
          >
            <svg
              viewBox="0 0 24 24"
              class="h-3.5 w-3.5"
              fill={starred(track) ? 'currentColor' : 'none'}
              stroke="currentColor"
              stroke-width="1.6"
              aria-hidden="true"
            >
              <path d="M12 20s-7-4.4-7-9.2A4 4 0 0 1 12 8a4 4 0 0 1 7 2.8C19 15.6 12 20 12 20Z" />
            </svg>
          </button>

          <div class="relative">
            <button
              type="button"
              data-menu-button
              onclick={(e) => {
                e.stopPropagation()
                menuFor = menuFor === i ? null : i
              }}
              onpointerdown={(e) => e.stopPropagation()}
              class="rounded p-1.5 text-ink-faint hover:bg-surface-2 hover:text-ink"
              aria-haspopup="menu"
              aria-expanded={menuFor === i}
              aria-label="More actions for {track.title}"
            >
              <svg viewBox="0 0 24 24" class="h-4 w-4" fill="currentColor" aria-hidden="true">
                <circle cx="12" cy="5" r="1.6" /><circle cx="12" cy="12" r="1.6" /><circle cx="12" cy="19" r="1.6" />
              </svg>
            </button>

            {#if menuFor === i}
              <div
                role="menu"
                tabindex="-1"
                aria-label="Actions for {track.title}"
                class="absolute right-0 top-8 z-30 w-52 rounded-lg border border-line bg-surface-2 py-1 shadow-xl"
                onkeydown={(e) => menuKey(e, i)}
              >
                <button
                  type="button" role="menuitem" class="menu-item"
                  onclick={() => {
                    player.playNext(track)
                    menuFor = null
                  }}>Play next</button
                >
                <button
                  type="button" role="menuitem" class="menu-item"
                  onclick={() => {
                    player.enqueue(track)
                    menuFor = null
                  }}>Add to queue</button
                >
                {#if track.albumId}
                  <a
                    href="/albums/{track.albumId}"
                    role="menuitem"
                    class="menu-item"
                    onclick={(e) => {
                      menuFor = null
                      followLink(e, `/albums/${track.albumId}`)
                    }}>Go to album</a
                  >
                {/if}
                {#if track.artistId}
                  <a
                    href="/artists/{track.artistId}"
                    role="menuitem"
                    class="menu-item"
                    onclick={(e) => {
                      menuFor = null
                      followLink(e, `/artists/${track.artistId}`)
                    }}>Go to artist</a
                  >
                {/if}
                <a
                  href="/tracks/{track.id}"
                  role="menuitem"
                  class="menu-item"
                  onclick={(e) => {
                    menuFor = null
                    followLink(e, `/tracks/${track.id}`)
                  }}>Track details</a
                >
                {#if onMove && i > 0}
                  <button
                    type="button" role="menuitem" class="menu-item"
                    onclick={() => {
                      onMove(i, i - 1)
                      menuFor = null
                    }}>Move up</button
                  >
                {/if}
                {#if onMove && i < tracks.length - 1}
                  <button
                    type="button" role="menuitem" class="menu-item"
                    onclick={() => {
                      onMove(i, i + 1)
                      menuFor = null
                    }}>Move down</button
                  >
                {/if}
                {#if onRemove}
                  <button
                    type="button" role="menuitem" class="menu-item text-red-300"
                    onclick={() => {
                      onRemove(i)
                      menuFor = null
                    }}>Remove from playlist</button
                  >
                {/if}
                <div class="my-1 border-t border-line/70"></div>
                <div role="group" aria-label="Rating" class="flex items-center gap-1 px-3 py-1">
                  {#each [1, 2, 3, 4, 5] as value (value)}
                    <button
                      type="button"
                      class="rounded p-0.5 {rating(track) >= value ? 'text-accent' : 'text-ink-faint hover:text-ink'}"
                      aria-label="{value} star{value === 1 ? '' : 's'}"
                      aria-pressed={rating(track) >= value}
                      onclick={() => rate(track, value)}
                    >
                      <svg viewBox="0 0 24 24" class="h-3.5 w-3.5" fill={rating(track) >= value ? 'currentColor' : 'none'} stroke="currentColor" stroke-width="1.5" aria-hidden="true">
                        <path d="M12 3l2.6 5.6 6.1.8-4.5 4.2 1.2 6-5.4-3-5.4 3 1.2-6L3.3 9.4l6.1-.8z" />
                      </svg>
                    </button>
                  {/each}
                </div>
              </div>
            {/if}
          </div>
        </div>
      </li>
    {/each}
  </ul>

  {#if tracks.length === 0}
    <p class="px-4 py-10 text-center text-sm text-ink-faint">{empty}</p>
  {/if}
</div>

<style>
  :global(.menu-item) {
    display: block;
    width: 100%;
    padding: 0.4rem 0.75rem;
    text-align: left;
    font-size: 0.75rem;
    color: var(--color-ink-dim);
  }
  :global(.menu-item:hover),
  :global(.menu-item:focus-visible) {
    background: var(--color-surface-1);
    color: var(--color-ink);
    outline: none;
  }
</style>
