<script lang="ts">
  import { pct } from '../lib/format'
  import { followLink } from '../lib/router.svelte'
  import Cover from './Cover.svelte'

  let {
    href,
    coverId,
    title,
    subtitle = '',
    meta = '',
    badge = '',
    progress = undefined,
    onplay = undefined,
    playLabel = 'Play',
    size = 300,
    wide = false,
  }: {
    href: string
    coverId?: string
    title: string
    subtitle?: string
    meta?: string
    badge?: string
    progress?: number
    onplay?: () => void
    playLabel?: string
    size?: number
    wide?: boolean
  } = $props()
</script>

<div class="group relative">
  <a
    {href}
    onclick={(e) => followLink(e, href)}
    class="block rounded-xl focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
  >
    {#if wide}
      <div class="flex items-center gap-3 rounded-xl border border-line bg-surface-1/50 p-2.5 transition-colors group-hover:border-accent/30 group-hover:bg-surface-2/60">
        <span class="relative h-16 w-16 shrink-0 overflow-hidden rounded-lg bg-surface-2">
          <Cover id={coverId} {size} rounded="rounded-none" />
        </span>
        <span class="min-w-0 flex-1">
          <span class="block truncate text-sm text-ink group-hover:text-accent">{title}</span>
          {#if subtitle}<span class="block truncate text-xs text-ink-dim">{subtitle}</span>{/if}
          {#if meta}<span class="mt-0.5 block truncate text-[11px] text-ink-dim">{meta}</span>{/if}
          {#if progress != undefined}
            <span class="mt-2 block h-1 overflow-hidden rounded-full bg-surface-2">
              <span class="block h-full rounded-full bg-accent/80" style="width: {pct(progress)}%"></span>
            </span>
          {/if}
        </span>
      </div>
    {:else}
      <div class="overflow-hidden rounded-xl border border-line bg-surface-1/50 transition-colors group-hover:border-accent/30 group-hover:bg-surface-2/60">
        <span class="relative block aspect-square bg-surface-2">
          <Cover id={coverId} {size} rounded="rounded-none" />
          <span class="pointer-events-none absolute inset-0 bg-gradient-to-t from-black/50 via-transparent to-transparent"></span>
          {#if badge}
            <span class="absolute left-2 top-2 rounded-full bg-black/60 px-2 py-0.5 text-[10px] font-medium uppercase tracking-wider text-white/90">
              {badge}
            </span>
          {/if}
          {#if progress != undefined}
            <span class="absolute inset-x-2 bottom-2 h-1 overflow-hidden rounded-full bg-white/25">
              <span class="block h-full rounded-full bg-accent" style="width: {pct(progress)}%"></span>
            </span>
          {/if}
        </span>
        <span class="block p-3">
          <span class="block truncate text-sm text-ink group-hover:text-accent">{title}</span>
          {#if subtitle}<span class="mt-0.5 block line-clamp-2 text-xs text-ink-dim" title={subtitle}>{subtitle}</span>{/if}
          {#if meta}<span class="mt-1 block truncate text-[11px] text-ink-dim">{meta}</span>{/if}
        </span>
      </div>
    {/if}
  </a>

  {#if onplay}
    <button
      type="button"
      onclick={(e) => {
        e.preventDefault()
        e.stopPropagation()
        onplay()
      }}
      class="absolute grid h-10 w-10 place-items-center rounded-full bg-accent text-surface-0 opacity-0 shadow-lg transition-opacity group-hover:opacity-100 focus-visible:opacity-100
        {wide ? 'right-3 top-1/2 -translate-y-1/2' : 'bottom-16 right-3'}"
      aria-label={playLabel}
      title={playLabel}
    >
      <svg viewBox="0 0 24 24" class="ml-0.5 h-4 w-4" fill="currentColor" aria-hidden="true"><path d="M8 5v14l11-7z" /></svg>
    </button>
  {/if}
</div>
