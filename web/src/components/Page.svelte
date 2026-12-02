<script lang="ts">
  import type { Snippet } from 'svelte'

  let {
    title,
    subtitle = '',
    actions = undefined,
    wide = false,
    children,
  }: {
    title: string
    subtitle?: string
    actions?: Snippet
    wide?: boolean
    children: Snippet
  } = $props()
</script>

<div class="mx-auto w-full {wide ? 'max-w-[1600px]' : 'max-w-6xl'} px-4 py-6 sm:px-6">
  <header class="mb-5 flex flex-wrap items-end justify-between gap-3">
    <div class="min-w-0">
      <h1
        id="page-title"
        tabindex="-1"
        class="truncate text-xl font-semibold tracking-tight text-ink outline-none sm:text-2xl"
      >
        {title}
      </h1>
      {#if subtitle}
        <p class="mt-1 truncate text-sm text-ink-dim">{subtitle}</p>
      {/if}
    </div>
    {#if actions}
      <div class="flex flex-wrap items-center gap-2">{@render actions()}</div>
    {/if}
  </header>
  {@render children()}
</div>
