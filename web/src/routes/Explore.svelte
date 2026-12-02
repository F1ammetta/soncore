<script lang="ts">
  import { onDestroy, onMount } from 'svelte'
  import { setPageTitle } from '../lib/title.svelte'
  import { api, subsonic, type ExplorePoint, type ExploreResult } from '../lib/api'
  import { player } from '../lib/player.svelte'
  import { followLink, router } from '../lib/router.svelte'
  import { toast } from '../lib/toast.svelte'
  import Cover from '../components/Cover.svelte'
  import Skeleton from '../components/Skeleton.svelte'

  type Space = 'embedding' | 'acoustic'
  type ColourMode = 'genre' | 'energy' | 'key'

  let data = $state<ExploreResult | null>(null)
  let loading = $state(true)
  let error = $state<string | null>(null)
  let space = $state<Space>('embedding')
  let colour = $state<ColourMode>('genre')
  let filter = $state('')
  let selected = $state<ExplorePoint | null>(null)
  let neighbours = $state<Set<string>>(new Set())
  let busy = $state(false)
  let showList = $state(false)

  // View transform: world [-1,1] → canvas pixels.
  let zoom = $state(1)
  let panX = $state(0)
  let panY = $state(0)
  let hover = $state<ExplorePoint | null>(null)
  let width = $state(900)
  let height = $state(600)

  let wrap = $state<HTMLDivElement | null>(null)
  let canvas = $state<HTMLCanvasElement | null>(null)
  let dragging = false
  let dragStart = { x: 0, y: 0, panX: 0, panY: 0 }

  const base = $derived(Math.min(width, height) * 0.44)

  const matches = $derived.by(() => {
    const term = filter.trim().toLowerCase()
    if (!term || !data) return null
    const set = new Set<string>()
    for (const p of data.points) {
      if (
        (p.title ?? '').toLowerCase().includes(term) ||
        (p.artist ?? '').toLowerCase().includes(term) ||
        (p.genre ?? '').toLowerCase().includes(term)
      ) {
        set.add(p.id)
      }
    }
    return set
  })

  const listed = $derived.by(() => {
    if (!data) return []
    if (!matches) return []
    return data.points.filter((p) => matches.has(p.id)).slice(0, 300)
  })

  onMount(() => {
    setPageTitle('Acoustic map')
    void load(false)
  })

  onDestroy(() => {
    observer?.disconnect()
  })

  let observer: ResizeObserver | null = null

  $effect(() => {
    if (!wrap) return
    observer?.disconnect()
    observer = new ResizeObserver((entries) => {
      const box = entries[0]?.contentRect
      if (!box) return
      width = Math.max(320, Math.round(box.width))
      height = Math.max(320, Math.round(box.height))
    })
    observer.observe(wrap)
    return () => observer?.disconnect()
  })

  // Canvas is not reactive: redraw whenever anything it reads changes.
  $effect(() => {
    draw()
    void data
    void colour
    void matches
    void selected
    void neighbours
    void hover
    void zoom
    void panX
    void panY
    void width
    void height
  })

  async function load(refresh: boolean) {
    loading = true
    error = null
    try {
      const result = await api.explore(space, refresh)
      data = result
      space = result.space
    } catch (err) {
      error = err instanceof Error ? err.message : 'could not build the map'
    } finally {
      loading = false
    }
  }

  async function changeSpace(next: Space) {
    if (next === space) return
    space = next
    selected = null
    neighbours = new Set()
    zoom = 1
    panX = 0
    panY = 0
    await load(false)
  }

  function onWheel(e: WheelEvent) {
    if (!canvas) return
    e.preventDefault()
    const rect = canvas.getBoundingClientRect()
    const mx = e.clientX - rect.left
    const my = e.clientY - rect.top
    const worldX = (mx - width / 2 - panX) / (base * zoom)
    const worldY = -(my - height / 2 - panY) / (base * zoom)
    const next = Math.min(8, Math.max(0.6, zoom * (e.deltaY < 0 ? 1.12 : 1 / 1.12)))
    zoom = next
    panX = mx - width / 2 - worldX * base * zoom
    panY = my - height / 2 + worldY * base * zoom
  }

  function onPointerDown(e: PointerEvent) {
    dragging = true
    dragStart = { x: e.clientX, y: e.clientY, panX, panY }
    ;(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
  }

  function onPointerMove(e: PointerEvent) {
    if (dragging) {
      panX = dragStart.panX + (e.clientX - dragStart.x)
      panY = dragStart.panY + (e.clientY - dragStart.y)
      return
    }
    hover = pointAt(e)
  }

  function onPointerUp() {
    dragging = false
  }

  function onClick(e: MouseEvent) {
    if (dragging) return
    const hit = pointAt(e)
    void select(hit)
  }

  function pointAt(e: MouseEvent): ExplorePoint | null {
    if (!canvas || !data || !canvas) return null
    const rect = canvas.getBoundingClientRect()
    const mx = e.clientX - rect.left
    const my = e.clientY - rect.top
    let best: ExplorePoint | null = null
    let bestDist = 10
    for (const p of data.points) {
      const [sx, sy] = screen(p)
      const d = Math.hypot(sx - mx, sy - my)
      if (d < bestDist) {
        bestDist = d
        best = p
      }
    }
    return best
  }

  async function select(point: ExplorePoint | null) {
    selected = point
    neighbours = new Set()
    if (!point) return
    try {
      const similar = await subsonic.similarSongs(point.id, 24)
      neighbours = new Set(similar.map((t) => t.id))
    } catch {
      /* neighbours are a bonus */
    }
  }

  function screen(p: ExplorePoint): [number, number] {
    return [width / 2 + p.x * base * zoom + panX, height / 2 - p.y * base * zoom + panY]
  }

  function colourFor(p: ExplorePoint): string {
    if (colour === 'energy') {
      const e = Math.max(0, Math.min(1, p.energy ?? 0.4))
      const hue = 175 - 130 * e // teal (low) → amber (high)
      return `hsl(${hue} 75% ${45 + 20 * e}%)`
    }
    if (colour === 'key') {
      const match = /^(\d+)([AB])$/.exec(p.key ?? '')
      if (!match) return '#5b6672'
      const hue = ((Number(match[1]) - 1) / 12) * 360
      return `hsl(${hue} ${match[2] === 'B' ? 70 : 55}% ${match[2] === 'B' ? 62 : 48}%)`
    }
    // Genre: a stable hue per tag, so the same genre keeps its colour.
    const genre = p.genre?.trim().toLowerCase() ?? ''
    if (!genre) return '#5b6672'
    let hash = 0
    for (let i = 0; i < genre.length; i++) hash = (hash * 31 + genre.charCodeAt(i)) | 0
    return `hsl(${Math.abs(hash) % 360} 62% 58%)`
  }

  function draw() {
    if (!canvas) return
    const dpr = window.devicePixelRatio || 1
    if (canvas.width !== Math.round(width * dpr) || canvas.height !== Math.round(height * dpr)) {
      canvas.width = Math.round(width * dpr)
      canvas.height = Math.round(height * dpr)
    }
    // Always resolve the context from the live canvas: toggling to the list
    // view recreates the element, and a cached context would keep drawing into
    // the detached one (the map came back blank).
    const ctx = canvas.getContext('2d')
    if (!ctx) return
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
    ctx.clearRect(0, 0, width, height)

    // Grid at world 0.5 steps, drawn faintly for orientation.
    ctx.strokeStyle = 'rgba(148,163,184,0.08)'
    ctx.lineWidth = 1
    for (let g = -1; g <= 1; g += 0.5) {
      const [gx] = screen({ id: '', x: g, y: 0 })
      const [, gy] = screen({ id: '', x: 0, y: g })
      ctx.beginPath()
      ctx.moveTo(gx, 0)
      ctx.lineTo(gx, height)
      ctx.moveTo(0, gy)
      ctx.lineTo(width, gy)
      ctx.stroke()
    }

    const focus = neighbours.size > 0 ? neighbours : null
    if (!data) return
    const radius = Math.max(1.6, Math.min(4.5, 2.2 * Math.sqrt(zoom)))
    for (const p of data.points) {
      const [sx, sy] = screen(p)
      if (sx < -20 || sy < -20 || sx > width + 20 || sy > height + 20) continue
      const isMatch = matches ? matches.has(p.id) : true
      const isSelected = selected?.id === p.id
      const isNeighbour = focus?.has(p.id) ?? false
      const alpha = !isMatch ? 0.12 : focus && !isNeighbour && !isSelected ? 0.18 : 0.85
      ctx.globalAlpha = alpha
      ctx.fillStyle = isSelected ? '#ffffff' : isNeighbour ? '#2dd4bf' : colourFor(p)
      ctx.beginPath()
      ctx.arc(sx, sy, isSelected ? radius + 2.5 : isNeighbour ? radius + 1.2 : radius, 0, Math.PI * 2)
      ctx.fill()
    }
    ctx.globalAlpha = 1

    if (hover) {
      const [sx, sy] = screen(hover)
      ctx.strokeStyle = 'rgba(255,255,255,0.8)'
      ctx.lineWidth = 1
      ctx.beginPath()
      ctx.arc(sx, sy, radius + 5, 0, Math.PI * 2)
      ctx.stroke()
    }
  }

  async function playSelected(mode: 'play' | 'next' | 'queue') {
    if (!selected) return
    busy = true
    try {
      const track = await subsonic.song(selected.id)
      if (mode === 'play') player.playTrack(track)
      else if (mode === 'next') player.playNext(track)
      else player.enqueue(track)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'could not load the track')
    } finally {
      busy = false
    }
  }

  const energyLabel = (p: ExplorePoint) =>
    p.energy == null ? '' : `${Math.round(p.energy * 100)}% energy`
</script>

<div class="mx-auto flex h-full w-full max-w-[1600px] flex-col px-4 py-4 sm:px-6">
  <header class="mb-3 flex flex-wrap items-end justify-between gap-3">
    <div>
      <h1 id="page-title" tabindex="-1" class="text-xl font-semibold tracking-tight text-ink outline-none sm:text-2xl">
        Acoustic map
      </h1>
      <p class="mt-1 text-sm text-ink-dim">
        {#if data}
          {data.plotted.toLocaleString()} of {data.total.toLocaleString()} tracks plotted in the
          {data.space === 'embedding' ? 'CLAP embedding' : 'acoustic feature'} space
          {data.cached ? '· cached' : ''}
        {:else}
          Two principal components of the analysis vectors: nearby points sound alike.
        {/if}
      </p>
    </div>

    <div class="flex flex-wrap items-center gap-2">
      <div class="flex rounded-lg border border-line bg-surface-1/60 p-1" role="group" aria-label="Vector space">
        {#each [{ id: 'embedding', label: 'Embedding' }, { id: 'acoustic', label: 'Acoustic' }] as opt (opt.id)}
          <button
            type="button"
            aria-pressed={space === opt.id}
            onclick={() => void changeSpace(opt.id as Space)}
            class="rounded-md px-2.5 py-1 text-xs {space === opt.id ? 'bg-accent/15 text-accent' : 'text-ink-dim hover:text-ink'}"
          >{opt.label}</button>
        {/each}
      </div>

      <label class="flex items-center gap-1 text-xs text-ink-dim">
        Colour
        <select
          bind:value={colour}
          class="rounded-lg border border-line bg-surface-1 px-2 py-1.5 text-xs text-ink focus:border-accent focus:outline-none"
        >
          <option value="genre">Genre</option>
          <option value="energy">Energy</option>
          <option value="key">Key</option>
        </select>
      </label>

      <button
        type="button"
        onclick={() => void load(true)}
        disabled={loading}
        class="rounded-lg border border-line px-3 py-1.5 text-xs text-ink-dim hover:border-accent/40 hover:text-accent disabled:opacity-40"
      >{loading ? 'Building…' : 'Refresh'}</button>

      <button
        type="button"
        aria-pressed={showList}
        onclick={() => (showList = !showList)}
        class="rounded-lg border border-line px-3 py-1.5 text-xs text-ink-dim hover:border-accent/40 hover:text-accent"
      >{showList ? 'Map' : 'List'}</button>
    </div>
  </header>

  <div class="mb-3 flex flex-wrap items-center gap-2">
    <label class="min-w-48 flex-1">
      <span class="sr-only">Find tracks on the map</span>
      <input
        bind:value={filter}
        type="search"
        placeholder="Find a track, artist or genre on the map…"
        class="w-full rounded-lg border border-line bg-surface-1 px-3 py-1.5 text-sm text-ink placeholder:text-ink-faint focus:border-accent focus:outline-none"
      />
    </label>
    {#if matches}
      <span class="text-[11px] text-ink-dim">{matches.size} match{matches.size === 1 ? '' : 'es'}</span>
    {/if}
    {#if selected}
      <button
        type="button"
        onclick={() => void select(null)}
        class="text-[11px] text-ink-dim hover:text-ink"
      >Clear selection</button>
    {/if}
  </div>

  {#if error}
    <div class="mb-3 flex items-center gap-3 rounded-lg border border-red-500/30 bg-red-950/20 px-3 py-2 text-xs text-red-200">
      <span class="flex-1">{error}</span>
      <button type="button" class="underline" onclick={() => void load(true)}>Retry</button>
    </div>
  {/if}

  {#if loading && !data}
    <Skeleton rows={10} />
  {:else if data && data.plotted === 0}
    <div class="rounded-xl border border-dashed border-line px-6 py-16 text-center">
      <p class="text-sm text-ink-dim">Nothing to plot yet.</p>
      <p class="mt-1 text-xs text-ink-dim">
        The map is built from analysis vectors. Run a scan and let the analyzer finish, then refresh.
      </p>
    </div>
  {:else if data}
    <div class="relative flex min-h-0 flex-1 gap-3">
      {#if !showList}
        <div bind:this={wrap} class="relative min-h-[420px] flex-1 overflow-hidden rounded-xl border border-line bg-surface-1/40">
          <button
            type="button"
            aria-label="Acoustic map. Click a point to select a track; use the zoom buttons below."
            class="relative block h-full w-full cursor-crosshair touch-none"
            onwheel={onWheel}
            onpointerdown={onPointerDown}
            onpointermove={onPointerMove}
            onpointerup={onPointerUp}
            onpointerleave={() => (hover = null)}
            onclick={onClick}
          >
            <canvas bind:this={canvas} class="pointer-events-none h-full w-full" aria-hidden="true"></canvas>
          </button>

          <!-- Keyboard/touch equivalents of the gestures, and the selection control. -->
          <div class="absolute bottom-2 right-2 flex items-center gap-1">
            <button
              type="button"
              onclick={() => (zoom = Math.min(8, zoom * 1.25))}
              class="grid h-8 w-8 place-items-center rounded-lg border border-line bg-surface-0/80 text-ink-dim hover:text-ink"
              aria-label="Zoom in"
            >+</button>
            <button
              type="button"
              onclick={() => (zoom = Math.max(0.6, zoom / 1.25))}
              class="grid h-8 w-8 place-items-center rounded-lg border border-line bg-surface-0/80 text-ink-dim hover:text-ink"
              aria-label="Zoom out"
            >−</button>
            <button
              type="button"
              onclick={() => {
                zoom = 1
                panX = 0
                panY = 0
              }}
              class="rounded-lg border border-line bg-surface-0/80 px-2 py-1.5 text-[11px] text-ink-dim hover:text-ink"
            >Reset view</button>
            {#if selected}
              <button
                type="button"
                onclick={() => void select(null)}
                class="rounded-lg border border-line bg-surface-0/80 px-2 py-1.5 text-[11px] text-ink-dim hover:text-ink"
              >Clear</button>
            {/if}
          </div>

          {#if hover && hover.id !== selected?.id}
            <div class="pointer-events-none absolute left-3 top-3 max-w-xs rounded-lg border border-line bg-surface-0/90 px-2.5 py-1.5 text-[11px] shadow-lg">
              <p class="truncate font-medium text-ink">{hover.title}</p>
              <p class="truncate text-ink-dim">{hover.artist}</p>
            </div>
          {/if}

          <div class="pointer-events-none absolute bottom-2 left-3 flex flex-wrap gap-2 text-[10px] text-ink-dim">
            {#if colour === 'energy'}
              <span class="inline-flex items-center gap-1"><i class="h-2 w-2 rounded-full bg-[hsl(175_75%_45%)]"></i>calm</span>
              <span class="inline-flex items-center gap-1"><i class="h-2 w-2 rounded-full bg-[hsl(45_75%_65%)]"></i>intense</span>
            {:else if colour === 'key'}
              <span>Camelot hue, minor darker</span>
            {:else}
              <span>One hue per genre</span>
            {/if}
            <span class="text-ink-dim/70">scroll to zoom · drag to pan · click a point</span>
          </div>
        </div>
      {:else}
        <div class="min-h-0 flex-1 overflow-y-auto rounded-xl border border-line bg-surface-1/40">
          {#if listed.length === 0}
            <p class="px-4 py-10 text-center text-sm text-ink-dim">
              {matches ? 'No tracks match that filter.' : 'Type above to search this space, or switch back to the map.'}
            </p>
          {:else}
            <ul class="divide-y divide-line/40">
              {#each listed as point (point.id)}
                <li class="flex items-center gap-3 px-3 py-2">
                  <button
                    type="button"
                    onclick={() => void select(point)}
                    class="min-w-0 flex-1 rounded text-left hover:underline"
                  >
                    <span class="block truncate text-xs text-ink">{point.title}</span>
                    <span class="block truncate text-[11px] text-ink-dim">
                      {point.artist}{point.genre ? ` · ${point.genre}` : ''}{point.key ? ` · ${point.key}` : ''}
                    </span>
                  </button>
                  <span class="w-20 text-right font-mono text-[10px] text-ink-dim tabular">{energyLabel(point)}</span>
                  <button
                    type="button"
                    onclick={() => select(point).then(() => playSelected('play'))}
                    class="rounded border border-line px-2 py-1 text-[10px] text-ink-dim hover:border-accent/40 hover:text-accent"
                  >Play</button>
                </li>
              {/each}
            </ul>
          {/if}
        </div>
      {/if}

      {#if selected}
        <aside
          class="absolute right-3 top-3 w-64 rounded-xl border border-line bg-surface-0/95 p-3 shadow-xl backdrop-blur"
          aria-label="Selected track"
        >
          <div class="mb-2 aspect-square w-full overflow-hidden rounded-lg ring-1 ring-line">
            <Cover id={selected.albumId} size={400} rounded="rounded-none" alt={selected.title ?? ''} />
          </div>
          <button
            type="button"
            class="block w-full truncate text-left text-sm font-medium text-ink hover:underline"
            onclick={() => router.go(`/tracks/${selected!.id}`)}
          >{selected.title}</button>
          <p class="truncate text-xs text-ink-dim">
            {selected.artist ?? 'Unknown artist'}
          </p>
          <p class="mt-1 truncate text-[11px] text-ink-dim">
            {selected.genre ?? 'no genre'}{selected.key ? ` · ${selected.key}` : ''}{selected.energy != null
              ? ` · ${Math.round(selected.energy * 100)}% energy`
              : ''}
          </p>

          <div class="mt-2 grid grid-cols-2 gap-1.5">
            <button
              type="button"
              onclick={() => void playSelected('play')}
              disabled={busy}
              class="rounded-lg bg-accent px-2 py-1.5 text-[11px] font-medium text-surface-0 disabled:opacity-40"
            >Play</button>
            <button
              type="button"
              onclick={() => void playSelected('next')}
              disabled={busy}
              class="rounded-lg border border-line px-2 py-1.5 text-[11px] text-ink-dim hover:border-accent/40 hover:text-accent disabled:opacity-40"
            >Play next</button>
            <button
              type="button"
              onclick={() => void playSelected('queue')}
              disabled={busy}
              class="rounded-lg border border-line px-2 py-1.5 text-[11px] text-ink-dim hover:border-accent/40 hover:text-accent disabled:opacity-40"
            >Queue</button>
            <a
              href="/tracks/{selected.id}"
              onclick={(e) => followLink(e, `/tracks/${selected!.id}`)}
              class="rounded-lg border border-line px-2 py-1.5 text-center text-[11px] text-ink-dim hover:border-accent/40 hover:text-accent"
            >Details</a>
          </div>
          {#if neighbours.size > 0}
            <p class="mt-2 text-[10px] text-accent">{neighbours.size} neighbours highlighted</p>
          {/if}
        </aside>
      {/if}
    </div>
  {/if}
</div>
