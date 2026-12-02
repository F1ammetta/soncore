<script lang="ts">
  import { toast } from '../lib/toast.svelte'
</script>

<div
  class="pointer-events-none fixed bottom-24 left-1/2 z-50 flex w-full max-w-sm -translate-x-1/2 flex-col gap-2 px-4 sm:bottom-28"
  role="status"
  aria-live="polite"
>
  {#each toast.items as item (item.id)}
    <div
      class="pointer-events-auto flex items-start gap-2 rounded-lg border px-3 py-2 text-sm shadow-lg backdrop-blur
        {item.kind === 'error'
        ? 'border-red-500/40 bg-red-950/80 text-red-200'
        : item.kind === 'success'
          ? 'border-accent/40 bg-teal-950/80 text-accent'
          : 'border-line bg-surface-2/90 text-ink'}"
    >
      <span class="min-w-0 flex-1">{item.message}</span>
      <button
        type="button"
        class="shrink-0 rounded p-0.5 text-ink-faint hover:text-ink"
        aria-label="Dismiss"
        onclick={() => toast.dismiss(item.id)}
      >
        <svg viewBox="0 0 24 24" class="h-3.5 w-3.5" fill="none" stroke="currentColor" stroke-width="1.8">
          <path d="M6 6l12 12M18 6 6 18" />
        </svg>
      </button>
    </div>
  {/each}
</div>
