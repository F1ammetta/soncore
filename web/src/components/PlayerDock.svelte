<script lang="ts">
  import { coverUrl, star, type Track } from '../lib/api'
  import { fmtTime, pct } from '../lib/format'
  import { player, type Quality } from '../lib/player.svelte'
  import { router } from '../lib/router.svelte'
  import Telemetry from './Telemetry.svelte'

  let starred = $state<Record<string, boolean>>({})
  let scrubbing = $state(false)
  let scrubValue = $state(0)

  const track = $derived(player.current)
  const isStarred = $derived(track ? (starred[track.id] ?? !!track.starredAt) : false)
  const progress = $derived(player.duration > 0 ? player.position / player.duration : 0)
  const buffered = $derived(player.duration > 0 ? player.buffered / player.duration : 0)
  const displayProgress = $derived(scrubbing ? scrubValue : progress)

  async function toggleStar() {
    if (!track) return
    const next = !isStarred
    starred = { ...starred, [track.id]: next }
    try {
      await star(track.id, next)
    } catch {
      starred = { ...starred, [track.id]: !next }
    }
  }

  function seekFromEvent(e: PointerEvent) {
    const el = e.currentTarget as HTMLElement
    const rect = el.getBoundingClientRect()
    const ratio = Math.min(1, Math.max(0, (e.clientX - rect.left) / rect.width))
    player.seek(ratio * player.duration)
  }

  function onScrubDown(e: PointerEvent) {
    if (!track || player.duration <= 0) return
    scrubbing = true
    const el = e.currentTarget as HTMLElement
    el.setPointerCapture(e.pointerId)
    const rect = el.getBoundingClientRect()
    scrubValue = Math.min(1, Math.max(0, (e.clientX - rect.left) / rect.width))
  }

  function onScrubMove(e: PointerEvent) {
    if (!scrubbing) return
    const el = e.currentTarget as HTMLElement
    const rect = el.getBoundingClientRect()
    scrubValue = Math.min(1, Math.max(0, (e.clientX - rect.left) / rect.width))
  }

  function onScrubUp(e: PointerEvent) {
    if (!scrubbing) return
    scrubbing = false
    seekFromEvent(e)
  }
</script>

{#if track}
  <footer class="relative z-20 border-t border-line bg-surface-1/95 backdrop-blur">
    <div class="ambient-glow pointer-events-none absolute inset-0 opacity-40"></div>

    <div class="relative mx-auto flex max-w-[1600px] items-center gap-3 px-3 py-2.5 sm:gap-4 sm:px-4">
      <!-- Left: identity -->
      <div class="flex min-w-0 flex-1 items-center gap-3 sm:w-[28%] sm:flex-none">
        <button
          type="button"
          onclick={() => router.go('/now-playing')}
          class="group relative h-12 w-12 shrink-0 overflow-hidden rounded-md ring-1 ring-line sm:h-14 sm:w-14"
          title="Open now playing"
        >
          {#if coverUrl(track.albumId, 128)}
            <img src={coverUrl(track.albumId, 128)} alt="" class="h-full w-full object-cover" />
          {/if}
          <span class="absolute inset-0 grid place-items-center bg-black/50 opacity-0 transition-opacity group-hover:opacity-100">
            <svg viewBox="0 0 24 24" class="h-5 w-5 text-white" fill="currentColor"><path d="M8 5v14l11-7z" /></svg>
          </span>
        </button>

        <div class="min-w-0">
          <div class="flex items-center gap-1.5">
            <span class="truncate text-sm font-medium text-ink" title={track.title}>{track.title}</span>
            <button
              type="button"
              onclick={toggleStar}
              class="shrink-0 rounded p-0.5 transition-colors {isStarred ? 'text-accent' : 'text-ink-faint hover:text-ink'}"
              title={isStarred ? 'Unstar' : 'Star'}
              aria-pressed={isStarred}
            >
              <svg viewBox="0 0 24 24" class="h-3.5 w-3.5" fill={isStarred ? 'currentColor' : 'none'} stroke="currentColor" stroke-width="1.6">
                <path d="M12 20s-7-4.4-7-9.2A4 4 0 0 1 12 8a4 4 0 0 1 7 2.8C19 15.6 12 20 12 20Z" />
              </svg>
            </button>
          </div>
          <div class="truncate text-xs text-ink-dim">{track.artist}</div>
          <div class="mt-1 hidden sm:block"><Telemetry {track} tone="bright" /></div>
        </div>
      </div>

      <!-- Center: transport -->
      <div class="flex flex-[2] flex-col items-center gap-1 sm:w-[44%] sm:flex-none">
        <div class="flex items-center gap-1 sm:gap-2">
          <button
            type="button"
            onclick={() => player.toggleShuffle()}
            class="hidden rounded p-1.5 sm:block {player.shuffle ? 'text-accent' : 'text-ink-faint hover:text-ink'}"
            title="Acoustic shuffle"
            aria-pressed={player.shuffle}
          >
            <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.6">
              <path d="M16 4h4v4M20 4l-6 6M4 20l6-6M16 20h4v-4M20 20l-5-5M4 4l5 5" />
            </svg>
          </button>

          <button type="button" onclick={() => player.prev()} class="rounded p-1.5 text-ink-dim hover:text-ink" title="Previous">
            <svg viewBox="0 0 24 24" class="h-5 w-5" fill="currentColor"><path d="M6 5h2v14H6zm3 7 9-7v14z" /></svg>
          </button>

          <button
            type="button"
            onclick={() => player.toggle()}
            class="grid h-9 w-9 place-items-center rounded-full bg-accent text-surface-0 transition-transform hover:scale-105"
            title={player.playing ? 'Pause' : 'Play'}
          >
            {#if player.playing}
              <svg viewBox="0 0 24 24" class="h-4 w-4" fill="currentColor"><path d="M7 5h4v14H7zM13 5h4v14h-4z" /></svg>
            {:else}
              <svg viewBox="0 0 24 24" class="ml-0.5 h-4 w-4" fill="currentColor"><path d="M8 5v14l11-7z" /></svg>
            {/if}
          </button>

          <button type="button" onclick={() => player.next()} class="rounded p-1.5 text-ink-dim hover:text-ink" title="Next">
            <svg viewBox="0 0 24 24" class="h-5 w-5" fill="currentColor"><path d="M16 5h2v14h-2zM6 5l9 7-9 7z" /></svg>
          </button>

          <button
            type="button"
            onclick={() => player.cycleRepeat()}
            class="hidden rounded p-1.5 sm:block {player.repeat === 'off' ? 'text-ink-faint hover:text-ink' : 'text-accent'}"
            title="Repeat: {player.repeat}"
            aria-pressed={player.repeat !== 'off'}
          >
            {#if player.repeat === 'one'}
              <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.6">
                <path d="M17 2l3 3-3 3M4 12V9a4 4 0 0 1 4-4h12M7 22l-3-3 3-3M20 12v3a4 4 0 0 1-4 4H4" />
                <text x="10" y="15" font-size="7" fill="currentColor" stroke="none">1</text>
              </svg>
            {:else}
              <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.6">
                <path d="M17 2l3 3-3 3M4 12V9a4 4 0 0 1 4-4h12M7 22l-3-3 3-3M20 12v3a4 4 0 0 1-4 4H4" />
              </svg>
            {/if}
          </button>
        </div>

        <div class="hidden w-full items-center gap-2 sm:flex">
          <span class="w-10 shrink-0 text-right font-mono text-[11px] text-ink-faint tabular">
            {fmtTime(displayProgress * player.duration)}
          </span>
          <div
            class="group relative h-4 flex-1 cursor-pointer touch-none"
            role="slider"
            tabindex="0"
            aria-label="Seek"
            aria-valuemin="0"
            aria-valuemax={Math.round(player.duration)}
            aria-valuenow={Math.round(player.position)}
            onpointerdown={onScrubDown}
            onpointermove={onScrubMove}
            onpointerup={onScrubUp}
            onkeydown={(e) => {
              if (e.key === 'ArrowRight') player.seek(player.position + 5)
              if (e.key === 'ArrowLeft') player.seek(player.position - 5)
            }}
          >
            <div class="absolute inset-x-0 top-1/2 h-1 -translate-y-1/2 rounded-full bg-line">
              <div class="absolute inset-y-0 left-0 rounded-full bg-ink-faint/40" style="width: {pct(buffered)}%"></div>
              <div class="absolute inset-y-0 left-0 rounded-full bg-accent" style="width: {pct(displayProgress)}%"></div>
            </div>
            <div
              class="absolute top-1/2 h-2.5 w-2.5 -translate-x-1/2 -translate-y-1/2 rounded-full bg-accent opacity-0 transition-opacity group-hover:opacity-100"
              style="left: {pct(displayProgress)}%"
            ></div>
          </div>
          <span class="w-10 shrink-0 font-mono text-[11px] text-ink-faint tabular">{fmtTime(player.duration)}</span>
        </div>
      </div>

      <!-- Right: context -->
      <div class="flex shrink-0 items-center justify-end gap-1 sm:w-[28%] sm:flex-none">
        <button
          type="button"
          onclick={() => router.go('/now-playing')}
          class="rounded p-1.5 text-ink-faint hover:text-ink"
          title="Lyrics"
        >
          <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.6">
            <path d="M4 5h16M4 10h10M4 15h16M4 20h7" />
          </svg>
        </button>

        <button
          type="button"
          onclick={() => (player.queueOpen = !player.queueOpen)}
          class="rounded p-1.5 text-ink-faint hover:text-ink {player.queueOpen ? 'text-accent' : ''}"
          title="Queue"
          aria-pressed={player.queueOpen}
        >
          <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.6">
            <path d="M4 6h16M4 12h16M4 18h10" />
          </svg>
        </button>

        <select
          class="hidden rounded border border-line bg-surface-2 px-1.5 py-1 text-[11px] text-ink-dim md:block"
          value={player.quality}
          onchange={(e) => player.setQuality((e.currentTarget as HTMLSelectElement).value as Quality)}
          title="Stream quality"
        >
          <option value="direct">Direct</option>
          <option value="opus160">Opus 160k</option>
          <option value="opus96">Opus 96k</option>
        </select>

        <div class="hidden items-center gap-1.5 md:flex">
          <button type="button" onclick={() => player.setMuted(!player.muted)} class="rounded p-1.5 text-ink-faint hover:text-ink" title="Mute">
            {#if player.muted || player.volume === 0}
              <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.6">
                <path d="M11 5 6 9H3v6h3l5 4zM16 9l5 6M21 9l-5 6" />
              </svg>
            {:else}
              <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.6">
                <path d="M11 5 6 9H3v6h3l5 4zM16 8a5 5 0 0 1 0 8" />
              </svg>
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
      <p class="relative px-4 pb-2 text-center text-[11px] text-red-400">{player.error}</p>
    {/if}
  </footer>
{/if}
