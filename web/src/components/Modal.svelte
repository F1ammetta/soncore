<script lang="ts">
  import type { Snippet } from 'svelte'

  let {
    title,
    onclose,
    children,
    footer = undefined,
    size = 'md',
  }: {
    title: string
    onclose: () => void
    children: Snippet
    footer?: Snippet
    size?: 'sm' | 'md' | 'lg'
  } = $props()

  let panel = $state<HTMLDivElement | null>(null)
  let previous: HTMLElement | null = null

  const width = $derived(size === 'lg' ? 'max-w-3xl' : size === 'sm' ? 'max-w-sm' : 'max-w-xl')

  $effect(() => {
    previous = (document.activeElement as HTMLElement) ?? null
    const first = panel?.querySelector<HTMLElement>(
      'input, textarea, button, [href], select, [tabindex]:not([tabindex="-1"])',
    )
    first?.focus()
    const previousOverflow = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    return () => {
      document.body.style.overflow = previousOverflow
      previous?.focus?.()
    }
  })

  function onKey(e: KeyboardEvent) {
    if (e.key === 'Escape') {
      e.preventDefault()
      onclose()
      return
    }
    if (e.key !== 'Tab' || !panel) return
    const focusable = Array.from(
      panel.querySelectorAll<HTMLElement>(
        'a[href], button:not([disabled]), input:not([disabled]), textarea, select, [tabindex]:not([tabindex="-1"])',
      ),
    ).filter((el) => el.offsetParent !== null)
    if (focusable.length === 0) return
    const first = focusable[0]
    const last = focusable[focusable.length - 1]
    if (e.shiftKey && document.activeElement === first) {
      e.preventDefault()
      last.focus()
    } else if (!e.shiftKey && document.activeElement === last) {
      e.preventDefault()
      first.focus()
    }
  }
</script>

<svelte:window onkeydown={onKey} />

<div class="fixed inset-0 z-50 flex items-start justify-center overflow-y-auto p-4 sm:items-center">
  <button
    type="button"
    class="fixed inset-0 h-full w-full cursor-default bg-black/60 backdrop-blur-sm"
    aria-label="Close dialog"
    onclick={onclose}
    tabindex="-1"
  ></button>

  <div
    bind:this={panel}
    role="dialog"
    aria-modal="true"
    aria-label={title}
    class="relative w-full {width} rounded-2xl border border-line bg-surface-1 shadow-2xl"
  >
    <header class="flex items-center justify-between gap-3 border-b border-line px-4 py-3">
      <h2 class="truncate text-sm font-medium text-ink">{title}</h2>
      <button
        type="button"
        onclick={onclose}
        class="rounded p-1.5 text-ink-faint hover:bg-surface-2 hover:text-ink"
        aria-label="Close"
      >
        <svg viewBox="0 0 24 24" class="h-4 w-4" fill="none" stroke="currentColor" stroke-width="1.6">
          <path d="M6 6l12 12M18 6 6 18" />
        </svg>
      </button>
    </header>
    <div class="max-h-[70vh] overflow-y-auto px-4 py-3">{@render children()}</div>
    {#if footer}
      <footer class="flex justify-end gap-2 border-t border-line px-4 py-3">{@render footer()}</footer>
    {/if}
  </div>
</div>
