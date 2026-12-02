<script lang="ts">
  import { subsonic } from '../lib/api'
  import { fmtTime, pct } from '../lib/format'
  import { player, type Quality } from '../lib/player.svelte'
  import { followLink, router } from '../lib/router.svelte'
  import { toast } from '../lib/toast.svelte'
  import Cover from './Cover.svelte'
  import Telemetry from './Telemetry.svelte'

  let starred = $state<Record<string, boolean>>({})
  let scrubbing = $state(false)
  let scrubValue = $state(0)

  const track = $derived(player.current)
  const isStarred = $derived(track ? (starred[track.id] ?? !!track.starredAt) : false)
  const displayProgress = $derived(scrubbing ? scrubValue : player.progress)

  async function toggleStar() {
    if (!track) return
    const next = !isStarred
    starred = { ...starred, [track.id]: next }
    try {
      await subsonic.star(track.id, next)
    } catch {
      starred = { ...starred, [track.id]: !next }
      toast.error('Could not update the favourite')
    }
  }

  function ratioFrom(e: PointerEvent): number {
    const rect = (e.currentTarget as HTMLElement).getBoundingClientRect()
    return Math.min(1, Math.max(0, (e.clientX - rect.left) / rect.width))
  }

  function onScrubDown(e: PointerEvent) {
    if (!track || player.duration <= 0) return
    scrubbing = true
    ;(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
    scrubValue = ratioFrom(e)
  }

  function onScrubMove(e: PointerEvent) {
    if (scrubbing) scrubValue = ratioFrom(e)
  }

  function onScrubUp(e: PointerEvent) {
    if (!scrubbing) return
    scrubbing = false
    player.seek(ratioFrom(e) * player.duration)
  }
</script>

{#if track}
  <footer class="relative z-20 border-t border-line bg-surface-1/95 backdrop-blur">
    <div class="ambient-glow pointer-events-none absolute inset-0 opacity-30" aria-hidden="true"></div>

    <!-- Progress: every size, including phones. -->
    <div class="relative flex items-center gap-2 px-3 pt-1.5 sm:px-4">
      <span class="w-9 shrink-0 text-right font-mono text-[10px] text-ink-dim tabular sm:w-10 sm:text-[11px]">
        {fmtTime(displayProgress * player.duration)}
      </span>
      <div
        class="group relative h-5 flex-1 cursor-pointer touch-none"
        role="slider"
        tabindex="0"
        aria-label="Seek"
        aria-valuemin="0"
        aria-valuemax={Math.round(player.duration)}
        aria-valuenow={Math.round(displayProgress * player.duration)}
        aria-valuetext="{fmtTime(displayProgress * player.duration)} of {fmtTime(player.duration)}"
        onpointerdown={onScrubDown}
        onpointermove={onScrubMove}
        onpointerup={onScrubUp}
        onkeydown={(e) => {
          if (e.key === 'ArrowRight') {
            e.preventDefault()
            player.seek(player.position + 5)
          }
          if (e.key === 'ArrowLeft') {
            e.preventDefault()
            player.seek(player.position - 5)
          }
          if (e.key === 'Home') {
            e.preventDefault()
            player.seek(0)
          }
        }}
      >
        <div class="absolute inset-x-0 top-1/2 h-1 -translate-y-1/2 rounded-full bg-line">
          <div class="absolute inset-y-0 left-0 rounded-full bg-ink-faint/40" style="width: {pct(player.progress > 0 ? player.buffered / player.duration : 0)}%"></div>
          <div class="absolute inset-y-0 left-0 rounded-full bg-accent" style="width: {pct(displayProgress)}%"></div>
        </div>
        <div
          class="absolute top-1/2 h-2.5 w-2.5 -translate-x-1/2 -translate-y-1/2 rounded-full bg-accent opacity-0 transition-opacity group-hover:opacity-100 group-focus-visible:opacity-100"
          style="left: {pct(displayProgress)}%"
        ></div>
      </div>
      <span class="w-9 shrink-0 font-mono text-[10px] text-ink-dim tabular sm:w-10 sm:text-[11px]">{fmtTime(player.duration)}</span>
    </div>

    <div class="relative mx-auto flex max-w-[1600px] items-center gap-2 px-3 pb-2 sm:gap-4 sm:px-4">
      <div class="flex min-w-0 flex-1 items-center gap-2.5 sm:w-[28%] sm:flex-none sm:gap-3">
        <a
          href="/now-playing"
          onclick={(e) => followLink(e, '/now-playing')}
          class="h-11 w-11 shrink-0 overflow-hidden rounded-md ring-1 ring-line sm:h-14 sm:w-14"
          aria-label="Open now playing"
        >
          <Cover id={track.albumId} size={128} rounded="rounded-none" />
        </a>

        <div class="min-w-0">
          <div class="flex items-center gap-1.5">
            <a
              href="/tracks/{track.id}"
              onclick={(e) => followLink(e, `/tracks/${track.id}`)}
              class="truncate text-sm font-medium text-ink hover:underline"
              title={track.title}>{track.title}</a
            >
          </div>
          <div class="truncate text-xs text-ink-dim">
            <a href="/artists/{track.artistId}" onclick={(e) => followLink(e, `/artists/${track.artistId}`)} class="hover:underline">
              {track.artist ?? 'Unknown artist'}
            </a>
          </div>
          <div class="mt-1 hidden sm:block"><Telemetry {track} tone="bright" /></div>
        </div>

        <button
          type="button"
          onclick={toggleStar}
          class="shrink-0 rounded p-1 {isStarred ? 'text-accent' : 'text-ink-faint hover:text-ink'}"
          title={isStarred ? 'Remove from favourites' : 'Add to favourites'}
          aria-pressed={isStarred}
          aria-label={isStarred ? 'Remove from favourites' : 'Add to favourites'}
        >
          <svg viewBox="0 0 24 24" class="h-4 w-4" fill={isStarred ? 'currentColor' : 'none'} stroke="currentColor" stroke-width="1.6" aria-hidden="true">
            <path d="M12 20s-7-4.4-7-9.2A4 4 0 0 1 12 8a4 4 0 0 1 7 2.8C19 15.6 12 20 12 20Z" />
          </svg>
        </button>
      </div>

      <div class="flex flex-1 items-center justify-center gap-1 sm:w-[44%] sm:flex-none sm:gap-2">
        <button
          type="button"
          onclick={() => player.toggleShuffle()}
          class="hidden rounded p-2 sm:block {player.shuffle ? 'text-accent' : 'text-ink-faint hover:text-ink'}"
          title="Shuffle"
          aria-pressed={player.shuffle}
          aria-label="Shuffle"
        >
          <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true">
            <path d="M16 4h4v4M20 4l-6 6M4 20l6-6M16 20h4v-4M20 20l-5-5M4 4l5 5" />
          </svg>
        </button>

        <button type="button" onclick={() => player.prev()} class="min-h-11 min-w-11 rounded p-2 text-ink-dim hover:text-ink" title="Previous" aria-label="Previous track">
          <svg viewBox="0 0 24 24" class="mx-auto h-5 w-5" fill="currentColor" aria-hidden="true"><path d="M6 5h2v14H6zm3 7 9-7v14z" /></svg>
        </button>

        <button
          type="button"
          onclick={() => player.toggle()}
          class="grid h-11 w-11 place-items-center rounded-full bg-accent text-surface-0 transition-transform hover:scale-105"
          title={player.playing ? 'Pause' : 'Play'}
          aria-label={player.playing ? 'Pause' : 'Play'}
        >
          {#if player.playing}
            <svg viewBox="0 0 24 24" class="h-5 w-5" fill="currentColor" aria-hidden="true"><path d="M7 5h4v14H7zM13 5h4v14h-4z" /></svg>
          {:else}
            <svg viewBox="0 0 24 24" class="ml-0.5 h-5 w-5" fill="currentColor" aria-hidden="true"><path d="M8 5v14l11-7z" /></svg>
          {/if}
        </button>

        <button type="button" onclick={() => player.next()} class="min-h-11 min-w-11 rounded p-2 text-ink-dim hover:text-ink" title="Next" aria-label="Next track">
          <svg viewBox="0 0 24 24" class="mx-auto h-5 w-5" fill="currentColor" aria-hidden="true"><path d="M16 5h2v14h-2zM6 5l9 7-9 7z" /></svg>
        </button>

        <button
          type="button"
          onclick={() => player.cycleRepeat()}
          class="hidden rounded p-2 sm:block {player.repeat === 'off' ? 'text-ink-faint hover:text-ink' : 'text-accent'}"
          title="Repeat: {player.repeat}"
          aria-pressed={player.repeat !== 'off'}
          aria-label="Repeat: {player.repeat}"
        >
          <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true">
            <path d="M17 2l3 3-3 3M4 12V9a4 4 0 0 1 4-4h12M7 22l-3-3 3-3M20 12v3a4 4 0 0 1-4 4H4" />
            {#if player.repeat === 'one'}<circle cx="12" cy="12.5" r="2" fill="currentColor" />{/if}
          </svg>
        </button>
      </div>

      <div class="flex shrink-0 items-center justify-end gap-1 sm:w-[28%] sm:flex-none">
        <button
          type="button"
          onclick={() => router.go('/now-playing')}
          class="hidden rounded p-2 text-ink-faint hover:text-ink sm:block"
          title="Lyrics"
          aria-label="Lyrics"
        >
          <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true"><path d="M4 5h16M4 10h10M4 15h16M4 20h7" /></svg>
        </button>

        <button
          type="button"
          onclick={() => (player.queueOpen = !player.queueOpen)}
          class="rounded p-2 text-ink-faint hover:text-ink {player.queueOpen ? 'text-accent' : ''}"
          title="Queue"
          aria-label="Queue"
          aria-pressed={player.queueOpen}
        >
          <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true"><path d="M4 6h16M4 12h16M4 18h10" /></svg>
        </button>

        <label class="hidden items-center gap-1 md:flex">
          <span class="sr-only">Stream quality</span>
          <select
            class="rounded border border-line bg-surface-2 px-1.5 py-1 text-[11px] text-ink-dim"
            value={player.quality}
            onchange={(e) => player.setQuality((e.currentTarget as HTMLSelectElement).value as Quality)}
          >
            <option value="direct">Direct</option>
            <option value="opus160">Opus 160k</option>
            <option value="opus96">Opus 96k</option>
          </select>
        </label>

        <div class="hidden items-center gap-1.5 md:flex">
          <button
            type="button"
            onclick={() => player.setMuted(!player.muted)}
            class="rounded p-2 text-ink-faint hover:text-ink"
            title="Mute"
            aria-label={player.muted ? 'Unmute' : 'Mute'}
          >
            {#if player.muted || player.volume === 0}
              <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true"><path d="M11 5 6 9H3v6h3l5 4zM16 9l5 6M21 9l-5 6" /></svg>
            {:else}
              <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true"><path d="M11 5 6 9H3v6h3l5 4zM16 8a5 5 0 0 1 0 8" /></svg>
            {/if}
          </button>
          <input
            type="range"
            min="0"
            max="1"
            step="0.01"
            value={player.volume}
            oninput={(e) => player.setVolume(Number((e.currentTarget as HTMLInputElement).value))}
            class="w-20"
            aria-label="Volume"
          />
        </div>
      </div>
    </div>

    {#if player.error}
      <p class="relative px-4 pb-2 text-center text-[11px] text-red-300" role="status">{player.error}</p>
    {/if}
  </footer>
{/if}
