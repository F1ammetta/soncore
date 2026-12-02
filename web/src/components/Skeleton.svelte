<script lang="ts">
  let { rows = 8 }: { rows?: number } = $props()
</script>

<div class="space-y-2" aria-hidden="true">
  {#each Array(rows) as _, i (i)}
    <div class="flex items-center gap-3 rounded-lg border border-line/40 px-3 py-2.5">
      <div class="h-6 w-6 animate-pulse rounded bg-surface-2"></div>
      <div class="h-9 w-9 animate-pulse rounded bg-surface-2"></div>
      <div class="flex-1 space-y-1.5">
        <div class="h-3 w-1/3 animate-pulse rounded bg-surface-2"></div>
        <div class="h-2.5 w-1/4 animate-pulse rounded bg-surface-2"></div>
      </div>
      <div class="h-2.5 w-10 animate-pulse rounded bg-surface-2"></div>
    </div>
  {/each}
</div>
