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
  const bufferedRatio = $derived(player.duration > 0 ? player.buffered / player.duration : 0)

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

  function onScrubKey(e: KeyboardEvent) {
    if (e.key === 'ArrowRight') {
      e.preventDefault()
      player.seek(player.position + 5)
    } else if (e.key === 'ArrowLeft') {
      e.preventDefault()
      player.seek(player.position - 5)
    } else if (e.key === 'Home') {
      e.preventDefault()
      player.seek(0)
    }
  }
</script>

{#if track}
  <footer class="relative z-20 shrink-0 border-t border-line bg-surface-1/95 backdrop-blur">
    <div class="ambient-glow pointer-events-none absolute inset-0 opacity-25" aria-hidden="true"></div>

    <!-- ============================== phones and portrait tablets -->
    <div class="relative lg:hidden">
      <div class="flex items-center gap-2 px-3 pt-1.5">
        <span class="w-9 shrink-0 text-right font-mono text-[10px] text-ink-dim tabular">
          {fmtTime(displayProgress * player.duration)}
        </span>
        <div
          class="group relative h-6 flex-1 cursor-pointer touch-none"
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
          onkeydown={onScrubKey}
        >
          <div class="absolute inset-x-0 top-1/2 h-1 -translate-y-1/2 overflow-hidden rounded-full bg-white/10">
            <div class="absolute inset-y-0 left-0 rounded-full bg-white/20" style="width: {pct(bufferedRatio)}%"></div>
            <div class="absolute inset-y-0 left-0 rounded-full bg-accent" style="width: {pct(displayProgress)}%"></div>
          </div>
          <div
            class="absolute top-1/2 h-3 w-3 -translate-x-1/2 -translate-y-1/2 rounded-full bg-accent shadow"
            style="left: {pct(displayProgress)}%"
          ></div>
        </div>
        <span class="w-9 shrink-0 font-mono text-[10px] text-ink-dim tabular">{fmtTime(player.duration)}</span>
      </div>

      <div class="flex items-center gap-1 px-2 pb-1.5 pt-0.5 md:grid md:grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] md:gap-3 md:px-3">
        <button
          type="button"
          onclick={() => router.go('/now-playing')}
          class="flex min-w-0 flex-1 items-center gap-2.5 rounded-lg px-1 py-1 text-left md:flex-none"
          aria-label="Open now playing"
        >
          <span class="relative h-11 w-11 shrink-0 overflow-hidden rounded-lg ring-1 ring-white/10">
            <Cover id={track.albumId} size={128} rounded="rounded-none" />
            {#if player.playing}
              <span class="absolute bottom-0.5 left-0.5 flex items-end gap-[2px] rounded bg-black/50 px-1 py-0.5" aria-hidden="true">
                <span class="h-1.5 w-[2px] animate-pulse bg-accent"></span>
                <span class="h-2.5 w-[2px] animate-pulse bg-accent [animation-delay:120ms]"></span>
                <span class="h-1 w-[2px] animate-pulse bg-accent [animation-delay:240ms]"></span>
              </span>
            {/if}
          </span>
          <span class="min-w-0">
            <span class="block truncate text-sm font-medium text-ink">{track.title}</span>
            <span class="block truncate text-[11px] text-ink-dim">{track.artist ?? 'Unknown artist'}</span>
          </span>
        </button>

        <div class="flex items-center gap-1 md:justify-self-center">
        <button type="button" onclick={() => player.prev()} class="grid h-10 w-9 place-items-center rounded-lg text-ink-dim active:bg-surface-2 md:hover:bg-surface-2 md:hover:text-ink" aria-label="Previous track">
          <svg viewBox="0 0 24 24" class="h-5 w-5" fill="currentColor" aria-hidden="true"><path d="M6 5h2v14H6zm3 7 9-7v14z" /></svg>
        </button>
        <button
          type="button"
          onclick={() => player.toggle()}
          class="grid h-10 w-10 place-items-center rounded-full bg-accent text-surface-0 shadow"
          aria-label={player.playing ? 'Pause' : 'Play'}
        >
          {#if player.playing}
            <svg viewBox="0 0 24 24" class="h-4 w-4" fill="currentColor" aria-hidden="true"><path d="M7 5h4v14H7zM13 5h4v14h-4z" /></svg>
          {:else}
            <svg viewBox="0 0 24 24" class="ml-0.5 h-4 w-4" fill="currentColor" aria-hidden="true"><path d="M8 5v14l11-7z" /></svg>
          {/if}
        </button>
        <button type="button" onclick={() => player.next()} class="grid h-10 w-9 place-items-center rounded-lg text-ink-dim active:bg-surface-2" aria-label="Next track">
          <svg viewBox="0 0 24 24" class="h-5 w-5" fill="currentColor" aria-hidden="true"><path d="M16 5h2v14h-2zM6 5l9 7-9 7z" /></svg>
        </button>
        </div>
        <div class="flex items-center justify-end md:justify-self-end">
          <button
            type="button"
            onclick={() => (player.queueOpen = !player.queueOpen)}
            class="grid h-10 w-9 place-items-center rounded-lg text-ink-dim active:bg-surface-2 md:hover:bg-surface-2 md:hover:text-ink {player.queueOpen ? 'text-accent' : ''}"
            aria-label="Queue"
            aria-pressed={player.queueOpen}
          >
            <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.8" aria-hidden="true"><path d="M4 7h16M4 12h16M4 17h9" /></svg>
          </button>
        </div>
      </div>

      {#if player.error}
        <p class="relative px-3 pb-1.5 text-center text-[11px] text-red-300" role="status">{player.error}</p>
      {/if}
    </div>

    <!-- ============================== desktop: identity · transport · context -->
    <div class="relative mx-auto hidden max-w-[1600px] items-center gap-4 px-4 py-2.5 lg:grid lg:grid-cols-[minmax(0,1fr)_minmax(0,30rem)_minmax(0,1fr)]">
      <div class="flex min-w-0 items-center gap-3">
        <a
          href="/now-playing"
          onclick={(e) => followLink(e, '/now-playing')}
          class="relative h-14 w-14 shrink-0 overflow-hidden rounded-lg ring-1 ring-white/10 transition-transform hover:scale-[1.02]"
          aria-label="Open now playing"
        >
          <Cover id={track.albumId} size={160} rounded="rounded-none" />
          {#if player.playing}
            <span class="absolute bottom-1 left-1 flex items-end gap-[2px] rounded bg-black/55 px-1 py-0.5" aria-hidden="true">
              <span class="h-2 w-[2px] animate-pulse bg-accent"></span>
              <span class="h-3 w-[2px] animate-pulse bg-accent [animation-delay:120ms]"></span>
              <span class="h-1.5 w-[2px] animate-pulse bg-accent [animation-delay:240ms]"></span>
            </span>
          {/if}
        </a>

        <div class="min-w-0">
          <a
            href="/tracks/{track.id}"
            onclick={(e) => followLink(e, `/tracks/${track.id}`)}
            class="block truncate text-sm font-medium text-ink hover:underline"
            title={track.title}>{track.title}</a
          >
          <div class="truncate text-xs text-ink-dim">
            <a href="/artists/{track.artistId}" onclick={(e) => followLink(e, `/artists/${track.artistId}`)} class="hover:text-ink hover:underline">
              {track.artist ?? 'Unknown artist'}
            </a>
            {#if track.album}
              <span class="text-line"> · </span>
              <a href="/albums/{track.albumId}" onclick={(e) => followLink(e, `/albums/${track.albumId}`)} class="hover:text-ink hover:underline">
                {track.album}
              </a>
            {/if}
          </div>
          <div class="mt-1 flex items-center gap-2">
            <Telemetry {track} tone="bright" />
            <button
              type="button"
              onclick={toggleStar}
              class="rounded p-1 {isStarred ? 'text-accent' : 'text-ink-faint hover:text-ink'}"
              title={isStarred ? 'Remove from favourites' : 'Add to favourites'}
              aria-pressed={isStarred}
              aria-label={isStarred ? 'Remove from favourites' : 'Add to favourites'}
            >
              <svg viewBox="0 0 24 24" class="h-3.5 w-3.5" fill={isStarred ? 'currentColor' : 'none'} stroke="currentColor" stroke-width="1.7" aria-hidden="true">
                <path d="M12 20s-7-4.4-7-9.2A4 4 0 0 1 12 8a4 4 0 0 1 7 2.8C19 15.6 12 20 12 20Z" />
              </svg>
            </button>
          </div>
        </div>
      </div>

      <div class="flex flex-col items-center gap-1">
        <div class="flex items-center gap-1.5">
          <button
            type="button"
            onclick={() => player.toggleShuffle()}
            class="grid h-8 w-8 place-items-center rounded-md {player.shuffle ? 'text-accent' : 'text-ink-faint hover:bg-surface-2 hover:text-ink'}"
            title="Shuffle"
            aria-label="Shuffle"
            aria-pressed={player.shuffle}
          >
            <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true">
              <path d="M16 4h4v4M20 4l-6 6M4 20l6-6M16 20h4v-4M20 20l-5-5M4 4l5 5" />
            </svg>
          </button>

          <button type="button" onclick={() => player.prev()} class="grid h-9 w-9 place-items-center rounded-full text-ink-dim hover:bg-surface-2 hover:text-ink" aria-label="Previous track">
            <svg viewBox="0 0 24 24" class="h-5 w-5" fill="currentColor" aria-hidden="true"><path d="M6 5h2v14H6zm3 7 9-7v14z" /></svg>
          </button>

          <button
            type="button"
            onclick={() => player.toggle()}
            class="mx-0.5 grid h-11 w-11 place-items-center rounded-full bg-accent text-surface-0 shadow-[0_2px_12px_rgba(45,212,191,0.25)] transition-transform hover:scale-105"
            title={player.playing ? 'Pause' : 'Play'}
            aria-label={player.playing ? 'Pause' : 'Play'}
          >
            {#if player.playing}
              <svg viewBox="0 0 24 24" class="h-5 w-5" fill="currentColor" aria-hidden="true"><path d="M7 5h4v14H7zM13 5h4v14h-4z" /></svg>
            {:else}
              <svg viewBox="0 0 24 24" class="ml-0.5 h-5 w-5" fill="currentColor" aria-hidden="true"><path d="M8 5v14l11-7z" /></svg>
            {/if}
          </button>

          <button type="button" onclick={() => player.next()} class="grid h-9 w-9 place-items-center rounded-full text-ink-dim hover:bg-surface-2 hover:text-ink" aria-label="Next track">
            <svg viewBox="0 0 24 24" class="h-5 w-5" fill="currentColor" aria-hidden="true"><path d="M16 5h2v14h-2zM6 5l9 7-9 7z" /></svg>
          </button>

          <button
            type="button"
            onclick={() => player.cycleRepeat()}
            class="grid h-8 w-8 place-items-center rounded-md {player.repeat === 'off' ? 'text-ink-faint hover:bg-surface-2 hover:text-ink' : 'text-accent'}"
            title="Repeat: {player.repeat}"
            aria-label="Repeat: {player.repeat}"
            aria-pressed={player.repeat !== 'off'}
          >
            <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true">
              <path d="M17 2l3 3-3 3M4 12V9a4 4 0 0 1 4-4h12M7 22l-3-3 3-3M20 12v3a4 4 0 0 1-4 4H4" />
              {#if player.repeat === 'one'}<circle cx="12" cy="12.5" r="2" fill="currentColor" />{/if}
            </svg>
          </button>
        </div>

        <div class="flex w-full items-center gap-2">
          <span class="w-10 text-right font-mono text-[11px] text-ink-dim tabular">{fmtTime(displayProgress * player.duration)}</span>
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
            onkeydown={onScrubKey}
          >
            <div class="absolute inset-x-0 top-1/2 h-1 -translate-y-1/2 overflow-hidden rounded-full bg-white/10">
              <div class="absolute inset-y-0 left-0 rounded-full bg-white/20" style="width: {pct(bufferedRatio)}%"></div>
              <div class="absolute inset-y-0 left-0 rounded-full bg-accent" style="width: {pct(displayProgress)}%"></div>
            </div>
            <div
              class="absolute top-1/2 h-3 w-3 -translate-x-1/2 -translate-y-1/2 rounded-full bg-accent opacity-0 shadow transition-opacity group-hover:opacity-100 group-focus-visible:opacity-100"
              style="left: {pct(displayProgress)}%"
            ></div>
          </div>
          <span class="w-10 font-mono text-[11px] text-ink-dim tabular">{fmtTime(player.duration)}</span>
        </div>
      </div>

      <div class="flex items-center justify-end gap-1">
        <button
          type="button"
          onclick={() => router.go('/now-playing')}
          class="grid h-9 w-9 place-items-center rounded-md text-ink-faint hover:bg-surface-2 hover:text-ink"
          title="Lyrics"
          aria-label="Lyrics"
        >
          <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true"><path d="M4 6h16M4 11h10M4 16h16M4 21h7" /></svg>
        </button>

        <button
          type="button"
          onclick={() => (player.queueOpen = !player.queueOpen)}
          class="grid h-9 w-9 place-items-center rounded-md {player.queueOpen ? 'bg-accent/10 text-accent' : 'text-ink-faint hover:bg-surface-2 hover:text-ink'}"
          title="Queue"
          aria-label="Queue"
          aria-pressed={player.queueOpen}
        >
          <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true"><path d="M4 6h16M4 12h16M4 18h10" /></svg>
        </button>

        <div class="mx-1 h-6 w-px bg-line" aria-hidden="true"></div>

        <label class="flex items-center gap-1">
          <span class="sr-only">Stream quality</span>
          <select
            class="rounded-md border border-line bg-surface-2/70 px-2 py-1 text-[11px] text-ink-dim hover:text-ink focus:border-accent focus:outline-none"
            value={player.quality}
            onchange={(e) => player.setQuality((e.currentTarget as HTMLSelectElement).value as Quality)}
          >
            <option value="direct">Direct</option>
            <option value="opus160">Opus 160k</option>
            <option value="opus96">Opus 96k</option>
          </select>
        </label>

        <button
          type="button"
          onclick={() => player.setMuted(!player.muted)}
          class="grid h-9 w-9 place-items-center rounded-md text-ink-faint hover:bg-surface-2 hover:text-ink"
          title="Mute"
          aria-label={player.muted ? 'Unmute' : 'Mute'}
        >
          {#if player.muted || player.volume === 0}
            <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true"><path d="M11 5 6 9H3v6h3l5 4zM16 9l5 6M21 9l-5 6" /></svg>
          {:else}
            <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true"><path d="M11 5 6 9H3v6h3l5 4zM16 8a5 5 0 0 1 0 8" /></svg>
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

    {#if player.error}
      <p class="relative hidden px-4 pb-2 text-center text-[11px] text-red-300 lg:block" role="status">{player.error}</p>
    {/if}
  </footer>
{/if}
