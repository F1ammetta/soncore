<script lang="ts">
  import { coverUrl } from '../lib/api'

  let {
    id,
    size = 300,
    alt = '',
    rounded = 'rounded-lg',
  }: { id?: string; size?: number; alt?: string; rounded?: string } = $props()

  let failed = $state(false)
  const src = $derived(!failed && id ? coverUrl(id, size) : null)
</script>

{#if src}
  <img
    {src}
    {alt}
    loading="lazy"
    class="h-full w-full object-cover {rounded}"
    onerror={() => (failed = true)}
  />
{:else}
  <div class="grid h-full w-full place-items-center bg-surface-2 {rounded}" aria-hidden="true">
    <svg viewBox="0 0 24 24" class="h-1/3 w-1/3 text-ink-faint/50" fill="none" stroke="currentColor" stroke-width="1.4">
      <path d="M9 18V6l10-2v12M9 18a3 3 0 1 1-3-3 3 3 0 0 1 3 3Zm10-2a3 3 0 1 1-3-3 3 3 0 0 1 3 3Z" />
    </svg>
  </div>
{/if}
