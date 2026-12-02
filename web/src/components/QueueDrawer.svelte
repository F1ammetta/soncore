<script lang="ts">
  import { fmtMs } from '../lib/format'
  import { player } from '../lib/player.svelte'
  import Cover from './Cover.svelte'

  let panel = $state<HTMLElement | null>(null)

  function close() {
    player.queueOpen = false
  }

  $effect(() => {
    if (!player.queueOpen) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') close()
    }
    window.addEventListener('keydown', onKey)
    panel?.focus()
    return () => window.removeEventListener('keydown', onKey)
  })
</script>

{#if player.queueOpen}
  <div class="fixed inset-0 z-40">
    <button
      type="button"
      class="absolute inset-0 h-full w-full cursor-default bg-black/50 backdrop-blur-sm"
      onclick={close}
      aria-label="Close queue"
      tabindex="-1"
    ></button>
    <div
      bind:this={panel}
      tabindex="-1"
      role="dialog"
      aria-modal="true"
      aria-label="Play queue"
      class="absolute inset-y-0 right-0 flex w-full max-w-sm flex-col border-l border-line bg-surface-1 shadow-2xl outline-none"
    >
      <header class="flex items-center justify-between gap-2 border-b border-line px-4 py-3">
        <div class="min-w-0">
          <h2 class="text-sm font-medium text-ink">Queue</h2>
          <p class="text-[11px] text-ink-dim">
            {player.queue.length} tracks · {player.shuffle ? 'shuffled' : 'in order'}
          </p>
        </div>
        <div class="flex items-center gap-1">
          <button
            type="button"
            onclick={() => player.clearQueue()}
            class="rounded px-2 py-1 text-[11px] text-ink-dim hover:bg-surface-2 hover:text-ink"
            disabled={player.queue.length === 0}
          >Clear</button>
          <button
            type="button"
            onclick={close}
            class="rounded p-1.5 text-ink-faint hover:bg-surface-2 hover:text-ink"
            aria-label="Close queue"
          >
            <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true"><path d="M6 6l12 12M18 6 6 18" /></svg>
          </button>
        </div>
      </header>

      <div class="min-h-0 flex-1 overflow-y-auto">
        {#each player.queue as track, i (track.id + ':' + i)}
          {@const active = i === player.index}
          <div
            class="group flex items-center gap-2 border-b border-line/40 px-2 py-2 hover:bg-surface-2/60
              {active ? 'bg-accent/5' : ''}"
          >
            <button
              type="button"
              onclick={() => player.jumpTo(i)}
              class="flex min-w-0 flex-1 items-center gap-3 rounded px-1 py-0.5 text-left"
              aria-label="Play {track.title}"
            >
              <span class="w-5 shrink-0 text-right font-mono text-[11px] text-ink-dim tabular">{i + 1}</span>
              <span class="h-8 w-8 shrink-0 overflow-hidden rounded ring-1 ring-line">
                <Cover id={track.albumId} size={64} rounded="rounded-none" />
              </span>
              <span class="min-w-0 flex-1">
                <span class="block truncate text-xs {active ? 'text-accent' : 'text-ink'}">{track.title}</span>
                <span class="block truncate text-[11px] text-ink-dim">{track.artist}</span>
              </span>
              <span class="font-mono text-[11px] text-ink-dim tabular">{fmtMs(track.durationMs)}</span>
            </button>

            <div class="flex shrink-0 items-center">
              <button
                type="button"
                onclick={() => player.move(i, i - 1)}
                disabled={i === 0}
                class="rounded p-1 text-ink-faint hover:text-ink disabled:opacity-30"
                aria-label="Move {track.title} up"
              >
                <svg viewBox="0 0 24 24" class="h-3.5 w-3.5" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><path d="m6 14 6-6 6 6" /></svg>
              </button>
              <button
                type="button"
                onclick={() => player.move(i, i + 1)}
                disabled={i === player.queue.length - 1}
                class="rounded p-1 text-ink-faint hover:text-ink disabled:opacity-30"
                aria-label="Move {track.title} down"
              >
                <svg viewBox="0 0 24 24" class="h-3.5 w-3.5" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><path d="m6 10 6 6 6-6" /></svg>
              </button>
              <button
                type="button"
                onclick={() => player.removeAt(i)}
                class="rounded p-1 text-ink-faint hover:text-red-300"
                aria-label="Remove {track.title} from the queue"
              >
                <svg viewBox="0 0 24 24" class="h-3.5 w-3.5" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><path d="M6 6l12 12M18 6 6 18" /></svg>
              </button>
            </div>
          </div>
        {/each}

        {#if player.queue.length === 0}
          <p class="px-4 py-10 text-center text-sm text-ink-faint">The queue is empty.</p>
        {/if}
      </div>
    </div>
  </div>
{/if}
