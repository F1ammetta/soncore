<script lang="ts">
  import type { Track } from '../lib/api'
  import { fmtAcoustic } from '../lib/format'

  let { track, tone = 'dim' }: { track: Track | null | undefined; tone?: 'dim' | 'bright' } = $props()

  const label = $derived(fmtAcoustic(track))
</script>

{#if label}
  <span
    class="inline-flex shrink-0 items-center rounded border border-line px-1.5 py-0.5 font-mono text-[11px] leading-none tabular
      {tone === 'bright' ? 'text-accent/90 border-accent/25 bg-accent/5' : 'text-ink-faint'}"
    title="Camelot key · tempo"
  >
    {label}
  </span>
{/if}
