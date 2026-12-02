<script lang="ts">
  import type { Snippet } from 'svelte'

  let {
    title,
    subtitle = '',
    action = undefined,
    children,
    loading = false,
    error = null,
    empty = null,
    onretry = undefined,
    cards = 6,
    wide = false,
  }: {
    title: string
    subtitle?: string
    action?: Snippet
    children: Snippet
    loading?: boolean
    error?: string | null
    empty?: string | Snippet | null
    onretry?: () => void
    cards?: number
    wide?: boolean
  } = $props()

  const id = $derived(`shelf-${title.toLowerCase().replace(/[^a-z0-9]+/g, '-')}`)
</script>

<section class="mt-10" aria-labelledby={id}>
  <div class="mb-3 flex flex-wrap items-baseline justify-between gap-2">
    <div class="min-w-0">
      <h2 id={id} class="text-lg font-medium tracking-tight text-ink">{title}</h2>
      {#if subtitle}<p class="text-xs text-ink-dim">{subtitle}</p>{/if}
    </div>
    {#if action}{@render action()}{/if}
  </div>

  {#if error}
    <div class="flex items-center gap-3 rounded-xl border border-red-500/30 bg-red-950/20 px-4 py-3 text-sm text-red-200">
      <span class="flex-1">{error}</span>
      {#if onretry}
        <button type="button" class="shrink-0 rounded-lg border border-red-400/40 px-3 py-1 text-xs hover:bg-red-900/30" onclick={onretry}>
          Retry
        </button>
      {/if}
    </div>
  {:else if loading}
    <div class="grid gap-4 {wide ? 'sm:grid-cols-2' : 'grid-cols-2 sm:grid-cols-3 lg:grid-cols-6'}">
      {#each Array(wide ? 2 : cards) as _, i (i)}
        <div class="animate-pulse rounded-xl border border-line/50 bg-surface-1/40 {wide ? 'h-24' : ''}">
          {#if !wide}<div class="aspect-square rounded-t-xl bg-surface-2"></div>{/if}
        </div>
      {/each}
    </div>
  {:else if empty}
    <div class="rounded-xl border border-dashed border-line px-6 py-8 text-center text-sm text-ink-dim">
      {#if typeof empty === 'string'}{empty}{:else}{@render empty()}{/if}
    </div>
  {:else}
    {@render children()}
  {/if}
</section>
