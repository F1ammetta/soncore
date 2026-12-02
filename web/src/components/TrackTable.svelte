<script lang="ts">
  import type { MixStep, Track } from '../lib/api'
  import { coverUrl } from '../lib/api'
  import { fmtMs, fmtQuality } from '../lib/format'
  import { player } from '../lib/player.svelte'
  import Telemetry from './Telemetry.svelte'

  let {
    tracks,
    steps = null,
    showHeader = true,
  }: {
    tracks: Track[]
    steps?: MixStep[] | null
    showHeader?: boolean
  } = $props()

  function play(track: Track) {
    player.playTrack(track, tracks)
  }

  function transitionFor(id: string): MixStep | null {
    return steps?.find((s) => s.track.id === id) ?? null
  }
</script>

<div class="overflow-hidden rounded-xl border border-line bg-surface-1/60">
  {#if showHeader}
    <div
      class="grid grid-cols-[2.25rem_1fr_auto] items-center gap-3 border-b border-line/70 px-3 py-2 text-[11px] uppercase tracking-wider text-ink-faint sm:grid-cols-[2.25rem_1fr_7rem_auto]"
    >
      <span>#</span>
      <span>Title</span>
      <span class="hidden sm:block">Acoustic</span>
      <span class="text-right">Time</span>
    </div>
  {/if}

  {#each tracks as track, i (track.id)}
    {@const active = player.current?.id === track.id}
    {@const step = transitionFor(track.id)}
    <button
      type="button"
      onclick={() => play(track)}
      class="group grid w-full grid-cols-[2.25rem_1fr_auto] items-center gap-3 border-b border-line/40 px-3 py-2.5 text-left last:border-b-0 hover:bg-surface-2/70 focus-visible:bg-surface-2/70 focus-visible:outline-none sm:grid-cols-[2.25rem_1fr_7rem_auto]
        {active ? 'bg-accent/5' : ''}"
    >
      <span class="relative flex h-6 w-6 items-center justify-center font-mono text-xs text-ink-faint">
        {#if active && player.playing}
          <span class="flex items-end gap-[2px]" aria-label="playing">
            <span class="h-3 w-[2px] animate-pulse bg-accent"></span>
            <span class="h-2 w-[2px] animate-pulse bg-accent [animation-delay:120ms]"></span>
            <span class="h-4 w-[2px] animate-pulse bg-accent [animation-delay:240ms]"></span>
          </span>
        {:else}
          <span class="tabular group-hover:hidden">{i + 1}</span>
          <svg class="hidden h-3.5 w-3.5 text-accent group-hover:block" viewBox="0 0 16 16" fill="currentColor">
            <path d="M4 2.5v11l9-5.5-9-5.5Z" />
          </svg>
        {/if}
      </span>

      <span class="min-w-0">
        <span class="flex items-center gap-2">
          <img
            src={coverUrl(track.albumId, 64) ?? ''}
            alt=""
            class="h-8 w-8 shrink-0 rounded object-cover ring-1 ring-line sm:hidden"
            loading="lazy"
          />
          <span class="min-w-0">
            <span class="block truncate text-sm {active ? 'text-accent' : 'text-ink'}">
              {track.title}
            </span>
            <span class="block truncate text-xs text-ink-dim">
              {track.artist ?? 'Unknown artist'}{track.album ? ` · ${track.album}` : ''}
            </span>
          </span>
        </span>
        {#if step}
          <span class="mt-1 flex items-center gap-2 text-[11px] text-ink-faint">
            <span class="font-mono">rel {Math.round(step.relevance * 100)}%</span>
            <span class="text-line">|</span>
            <span class="font-mono">
              {step.keyRelation ?? 'unknown'}
              {#if step.bpmDelta}
                ({step.bpmDelta > 0 ? '+' : ''}{Math.round(step.bpmDelta)} BPM)
              {/if}
            </span>
          </span>
        {/if}
      </span>

      <span class="hidden sm:block"><Telemetry {track} /></span>

      <span class="flex items-center gap-2 justify-self-end font-mono text-xs text-ink-faint tabular">
        <span class="hidden md:inline">{fmtQuality(track)}</span>
        <span>{fmtMs(track.durationMs)}</span>
      </span>
    </button>
  {/each}

  {#if tracks.length === 0}
    <p class="px-4 py-8 text-center text-sm text-ink-faint">Nothing here yet.</p>
  {/if}
</div>
