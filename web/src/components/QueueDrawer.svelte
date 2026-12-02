<script lang="ts">
  import { coverUrl } from '../lib/api'
  import { fmtMs } from '../lib/format'
  import { player } from '../lib/player.svelte'

  function close() {
    player.queueOpen = false
  }
</script>

{#if player.queueOpen}
  <div class="fixed inset-0 z-30">
    <button
      type="button"
      class="absolute inset-0 h-full w-full bg-black/50 backdrop-blur-sm"
      onclick={close}
      aria-label="Close queue"
    ></button>
    <aside
      class="absolute inset-y-0 right-0 flex w-full max-w-sm flex-col border-l border-line bg-surface-1 shadow-2xl"
    >
      <header class="flex items-center justify-between border-b border-line px-4 py-3">
        <div>
          <h2 class="text-sm font-medium text-ink">Queue</h2>
          <p class="text-[11px] text-ink-faint">{player.queue.length} tracks · {player.shuffle ? 'shuffled' : 'in order'}</p>
        </div>
        <button type="button" onclick={close} class="rounded p-1.5 text-ink-faint hover:bg-surface-2 hover:text-ink" title="Close">
          <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.6"><path d="M6 6l12 12M18 6 6 18" /></svg>
        </button>
      </header>

      <div class="min-h-0 flex-1 overflow-y-auto">
        {#each player.queue as track, i (track.id + i)}
          {@const active = i === player.index}
          <button
            type="button"
            onclick={() => player.jumpTo(i)}
            class="flex w-full items-center gap-3 border-b border-line/40 px-3 py-2 text-left hover:bg-surface-2/60
              {active ? 'bg-accent/5' : ''}"
          >
            <span class="w-5 shrink-0 text-right font-mono text-[11px] text-ink-faint tabular">{i + 1}</span>
            {#if coverUrl(track.albumId, 64)}
              <img src={coverUrl(track.albumId, 64)} alt="" class="h-8 w-8 shrink-0 rounded object-cover ring-1 ring-line" loading="lazy" />
            {/if}
            <span class="min-w-0 flex-1">
              <span class="block truncate text-xs {active ? 'text-accent' : 'text-ink'}">{track.title}</span>
              <span class="block truncate text-[11px] text-ink-faint">{track.artist}</span>
            </span>
            <span class="font-mono text-[11px] text-ink-faint tabular">{fmtMs(track.durationMs)}</span>
          </button>
        {/each}

        {#if player.queue.length === 0}
          <p class="px-4 py-8 text-center text-sm text-ink-faint">Queue is empty.</p>
        {/if}
      </div>
    </aside>
  </div>
{/if}
