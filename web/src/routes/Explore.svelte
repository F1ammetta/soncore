<script lang="ts">
  import { onDestroy, onMount, tick } from 'svelte'
  import { setPageTitle } from '../lib/title.svelte'
  import {
    api,
    subsonic,
    type ExploreAxis,
    type ExplorePoint,
    type ExploreResult,
  } from '../lib/api'
  import { player } from '../lib/player.svelte'
  import { followLink, router } from '../lib/router.svelte'
  import { toast } from '../lib/toast.svelte'
  import Cover from '../components/Cover.svelte'
  import Skeleton from '../components/Skeleton.svelte'

  type Space = 'embedding' | 'acoustic'
  type ColourMode = 'cluster' | 'genre' | 'energy' | 'key'

  // Twelve distinguishable hues on the dark surface. Cluster ids index this
  // list directly; the legend uses the same function.
  const CLUSTER_COLOURS = [
    '#2dd4bf',
    '#60a5fa',
    '#a78bfa',
    '#f472b6',
    '#fbbf24',
    '#4ade80',
    '#f87171',
    '#22d3ee',
    '#a3e635',
    '#fb923c',
    '#818cf8',
    '#94a3b8',
  ]
  const GENRE_COLOURS = CLUSTER_COLOURS
  const OTHER_COLOUR = '#5b6672'
  const NO_GENRE_COLOUR = '#475569'

  let data = $state<ExploreResult | null>(null)
  let loading = $state(true)
  let error = $state<string | null>(null)
  let space = $state<Space>('embedding')
  let colour = $state<ColourMode>('cluster')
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
  let hoverAt = $state({ x: 0, y: 0 })
  let width = $state(900)
  let height = $state(600)

  let wrap = $state<HTMLDivElement | null>(null)
  let canvas = $state<HTMLCanvasElement | null>(null)
  let observer: ResizeObserver | null = null
  let needsFit = false

  // Pointer bookkeeping lives outside Svelte state: it changes on every move
  // and never needs to trigger a render by itself.
  const pointers = new Map<number, { x: number; y: number }>()
  let pinch: { dist: number; zoom: number; panX: number; panY: number; midX: number; midY: number } | null =
    null
  let dragStart = { x: 0, y: 0, panX: 0, panY: 0 }
  let dragging = $state(false)
  let moved = false

  // The two components are arbitrary axes, so the view may use independent
  // scales. This fills a wide panel instead of fitting the data into a square
  // and leaving two thirds of the canvas empty.
  const baseX = $derived((width / 2) * 0.94)
  const baseY = $derived((height / 2) * 0.94)
  const lowZoom = $derived(zoom < 2.2 && (data?.points.length ?? 0) > 350)

  const explainedX = $derived(Math.round((data?.explained.x ?? 0) * 100))
  const explainedY = $derived(Math.round((data?.explained.y ?? 0) * 100))
  const axisXHint = $derived(axisHint(data?.axes.x, 'PC1'))
  const axisYHint = $derived(axisHint(data?.axes.y, 'PC2'))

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
    const source = matches ? data.points.filter((p) => matches.has(p.id)) : [...data.points]
    source.sort(
      (a, b) =>
        (a.title ?? '').localeCompare(b.title ?? '') ||
        (a.artist ?? '').localeCompare(b.artist ?? ''),
    )
    return source.slice(0, 300)
  })

  const topGenres = $derived.by(() => {
    if (!data) return []
    const counts = new Map<string, { label: string; count: number }>()
    for (const p of data.points) {
      const label = genreKey(p.genre)
      if (!label) continue
      const key = label.toLowerCase()
      const current = counts.get(key) ?? { label, count: 0 }
      current.count++
      counts.set(key, current)
    }
    return [...counts.values()].sort((a, b) => b.count - a.count).slice(0, 12)
  })

  const genreColours = $derived.by(() => {
    const map = new Map<string, string>()
    topGenres.forEach((g, i) => map.set(g.label.toLowerCase(), GENRE_COLOURS[i % GENRE_COLOURS.length]))
    return map
  })

  const legend = $derived.by(() => {
    if (!data) return []
    if (colour === 'cluster') {
      return data.clusters.map((c) => ({
        label: `${c.label} (${c.size})`,
        colour: clusterColour(c.id),
      }))
    }
    if (colour === 'genre') {
      const items = topGenres.map((g, i) => ({
        label: g.label,
        colour: GENRE_COLOURS[i % GENRE_COLOURS.length],
      }))
      items.push({ label: 'no genre', colour: NO_GENRE_COLOUR })
      items.push({ label: 'other', colour: OTHER_COLOUR })
      return items
    }
    if (colour === 'energy') {
      return [
        { label: 'calm', colour: 'hsl(175 75% 45%)' },
        { label: 'mid', colour: 'hsl(120 70% 52%)' },
        { label: 'intense', colour: 'hsl(45 75% 65%)' },
      ]
    }
    return []
  })

  const selectedCluster = $derived.by(() => {
    const sel = selected
    if (!sel || !data) return undefined
    return data.clusters.find((c) => c.id === sel.cluster)
  })

  const tooltipLeft = $derived(Math.max(8, Math.min(width - 248, hoverAt.x + 14)))
  const tooltipTop = $derived(Math.max(8, Math.min(height - 74, hoverAt.y + 14)))

  onMount(() => {
    setPageTitle('Acoustic map')
    void load(false)
  })

  onDestroy(() => {
    observer?.disconnect()
  })

  $effect(() => {
    if (!wrap) return
    observer?.disconnect()
    observer = new ResizeObserver((entries) => {
      const box = entries[0]?.contentRect
      if (!box) return
      width = Math.max(320, Math.round(box.width))
      height = Math.max(320, Math.round(box.height))
      if (needsFit) {
        fitView()
        needsFit = false
      }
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
      let result: ExploreResult
      try {
        result = await api.explore(space, refresh)
      } catch (err) {
        // A server built without CLAP weights has no embedding space. Fall
        // back once instead of showing an error on first visit.
        if (space === 'embedding' && /no embeddings/i.test(String(err))) {
          space = 'acoustic'
          result = await api.explore('acoustic', refresh)
        } else {
          throw err
        }
      }
      data = result
      space = result.space
      selected = null
      neighbours = new Set()
      needsFit = true
      await tick()
      const box = wrap?.getBoundingClientRect()
      if (box) {
        width = Math.max(320, Math.round(box.width))
        height = Math.max(320, Math.round(box.height))
      }
      fitView()
      needsFit = false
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
    await load(false)
  }

  function fitView() {
    if (!data || data.points.length === 0) {
      zoom = 1
      panX = 0
      panY = 0
      return
    }
    // Projection coordinates are clipped to [-1, 1] on both axes, so "fit"
    // is the identity: the bases already leave a small border.
    zoom = 1
    panX = 0
    panY = 0
  }

  function focusSelected() {
    const sel = selected
    if (!sel || !data) return
    const points = data.points.filter((p) => p.id === sel.id || neighbours.has(p.id))
    let minX = Infinity
    let maxX = -Infinity
    let minY = Infinity
    let maxY = -Infinity
    for (const p of points) {
      minX = Math.min(minX, p.x)
      maxX = Math.max(maxX, p.x)
      minY = Math.min(minY, p.y)
      maxY = Math.max(maxY, p.y)
    }
    const spanX = Math.max(0.08, maxX - minX)
    const spanY = Math.max(0.08, maxY - minY)
    zoom = clamp(
      Math.min((width - 120) / (spanX * baseX), (height - 120) / (spanY * baseY)),
      1.4,
      6,
    )
    panX = -((minX + maxX) / 2) * baseX * zoom
    panY = ((minY + maxY) / 2) * baseY * zoom
  }

  function zoomAt(mx: number, my: number, next: number) {
    const worldX = (mx - width / 2 - panX) / (baseX * zoom)
    const worldY = -(my - height / 2 - panY) / (baseY * zoom)
    zoom = clamp(next, 0.6, 8)
    panX = mx - width / 2 - worldX * baseX * zoom
    panY = my - height / 2 + worldY * baseY * zoom
  }

  function onWheel(e: WheelEvent) {
    if (!canvas) return
    e.preventDefault()
    const rect = canvas.getBoundingClientRect()
    const mx = e.clientX - rect.left
    const my = e.clientY - rect.top
    zoomAt(mx, my, zoom * (e.deltaY < 0 ? 1.12 : 1 / 1.12))
  }

  function onPointerDown(e: PointerEvent) {
    if (!canvas) return
    ;(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
    pointers.set(e.pointerId, { x: e.clientX, y: e.clientY })
    if (pointers.size === 2) {
      const [a, b] = [...pointers.values()]
      pinch = {
        dist: Math.max(1, Math.hypot(a.x - b.x, a.y - b.y)),
        zoom,
        panX,
        panY,
        midX: (a.x + b.x) / 2,
        midY: (a.y + b.y) / 2,
      }
      dragging = false
      moved = true
      hover = null
      return
    }
    dragStart = { x: e.clientX, y: e.clientY, panX, panY }
    dragging = false
    moved = false
  }

  function onPointerMove(e: PointerEvent) {
    if (!pointers.has(e.pointerId)) {
      updateHover(e)
      return
    }
    pointers.set(e.pointerId, { x: e.clientX, y: e.clientY })

    if (pointers.size === 2 && pinch) {
      const [a, b] = [...pointers.values()]
      const dist = Math.max(1, Math.hypot(a.x - b.x, a.y - b.y))
      const midX = (a.x + b.x) / 2
      const midY = (a.y + b.y) / 2
      const worldX = (pinch.midX - width / 2 - pinch.panX) / (baseX * pinch.zoom)
      const worldY = -(pinch.midY - height / 2 - pinch.panY) / (baseY * pinch.zoom)
      const next = clamp((pinch.zoom * dist) / pinch.dist, 0.6, 8)
      zoom = next
      panX = midX - width / 2 - worldX * baseX * next
      panY = midY - height / 2 + worldY * baseY * next
      return
    }

    if (!dragging && Math.hypot(e.clientX - dragStart.x, e.clientY - dragStart.y) > 4) {
      dragging = true
      moved = true
      hover = null
    }
    if (dragging) {
      panX = dragStart.panX + (e.clientX - dragStart.x)
      panY = dragStart.panY + (e.clientY - dragStart.y)
      return
    }
    updateHover(e)
  }

  function onPointerUp(e: PointerEvent) {
    pointers.delete(e.pointerId)
    if (pinch) {
      if (pointers.size < 2) pinch = null
      dragging = false
      moved = true
      const remaining = [...pointers.values()][0]
      if (remaining) dragStart = { x: remaining.x, y: remaining.y, panX, panY }
      return
    }
    const wasDragging = dragging || moved
    dragging = false
    moved = false
    if (!wasDragging) {
      void select(pointAt(e))
    }
  }

  function onPointerCancel(e: PointerEvent) {
    pointers.delete(e.pointerId)
    pinch = null
    dragging = false
    moved = false
  }

  function onKeyDown(e: KeyboardEvent) {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault()
      selectNearestToCenter()
      return
    }
    if (e.key === 'ArrowLeft') {
      e.preventDefault()
      panX += 48
    } else if (e.key === 'ArrowRight') {
      e.preventDefault()
      panX -= 48
    } else if (e.key === 'ArrowUp') {
      e.preventDefault()
      panY += 48
    } else if (e.key === 'ArrowDown') {
      e.preventDefault()
      panY -= 48
    } else if (e.key === '+' || e.key === '=') {
      e.preventDefault()
      zoomAt(width / 2, height / 2, zoom * 1.3)
    } else if (e.key === '-' || e.key === '_') {
      e.preventDefault()
      zoomAt(width / 2, height / 2, zoom / 1.3)
    } else if (e.key === '0') {
      e.preventDefault()
      fitView()
    }
  }

  function updateHover(e: PointerEvent) {
    if (!canvas) return
    const rect = canvas.getBoundingClientRect()
    hoverAt = { x: e.clientX - rect.left, y: e.clientY - rect.top }
    hover = pointAt(e)
  }

  function pointAt(e: MouseEvent | PointerEvent): ExplorePoint | null {
    if (!canvas || !data) return null
    const rect = canvas.getBoundingClientRect()
    const mx = e.clientX - rect.left
    const my = e.clientY - rect.top
    const tolerance = Math.max(8, Math.min(16, 8 + zoom))
    let best: ExplorePoint | null = null
    let bestDist = tolerance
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

  function selectNearestToCenter() {
    if (!data) return
    const cx = width / 2
    const cy = height / 2
    let best: ExplorePoint | null = null
    let bestDist = Infinity
    for (const p of data.points) {
      const [sx, sy] = screen(p)
      const d = Math.hypot(sx - cx, sy - cy)
      if (d < bestDist) {
        bestDist = d
        best = p
      }
    }
    void select(best)
  }

  async function select(point: ExplorePoint | null) {
    selected = point
    neighbours = new Set()
    if (!point) return
    const requested = point.id
    try {
      const ids = await api.exploreNeighbours(point.id, space, 24)
      if (selected?.id === requested) neighbours = new Set(ids)
    } catch {
      /* neighbours are a bonus */
    }
  }

  function screen(p: ExplorePoint): [number, number] {
    return [width / 2 + p.x * baseX * zoom + panX, height / 2 - p.y * baseY * zoom + panY]
  }

  function clusterColour(id: number): string {
    const i = ((id % CLUSTER_COLOURS.length) + CLUSTER_COLOURS.length) % CLUSTER_COLOURS.length
    return CLUSTER_COLOURS[i]
  }

  function colourFor(p: ExplorePoint): string {
    if (colour === 'cluster') return clusterColour(p.cluster)
    if (colour === 'energy') {
      const e = Math.max(0, Math.min(1, p.energy ?? 0.4))
      const hue = 175 - 130 * e
      return `hsl(${hue} 75% ${45 + 20 * e}%)`
    }
    if (colour === 'key') {
      const match = /^(\d+)([AB])$/.exec(p.key ?? '')
      if (!match) return OTHER_COLOUR
      const hue = ((Number(match[1]) - 1) / 12) * 360
      return `hsl(${hue} ${match[2] === 'B' ? 70 : 55}% ${match[2] === 'B' ? 62 : 48}%)`
    }
    const genre = genreKey(p.genre)
    if (!genre) return NO_GENRE_COLOUR
    return genreColours.get(genre.toLowerCase()) ?? OTHER_COLOUR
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

    drawGrid(ctx)
    if (!data || data.points.length === 0) return

    const showRegions = colour === 'cluster' && zoom < 2.6
    const groups = showRegions ? clusterGroups() : []
    // Hulls are only useful where the regions are compact; drawing every hull
    // turns the embedding view into crossing lines. Labels, below, mark every
    // cluster instead.
    if (showRegions) drawClusterHulls(ctx, groups.slice(0, width < 640 ? 2 : 3))

    drawPoints(ctx)
    drawNeighbourLines(ctx)
    drawFocus(ctx)
    if (!lowZoom) drawTrackLabels(ctx)
    if (showRegions) drawClusterLabels(ctx, groups)
    if (hover) drawHoverRing(ctx, hover)
  }

  function drawGrid(ctx: CanvasRenderingContext2D) {
    ctx.strokeStyle = 'rgba(148,163,184,0.07)'
    ctx.lineWidth = 1
    for (let g = -1; g <= 1; g += 0.5) {
      const [gx] = screen({ id: '', x: g, y: 0, cluster: 0 })
      const [, gy] = screen({ id: '', x: 0, y: g, cluster: 0 })
      ctx.beginPath()
      ctx.moveTo(gx, 0)
      ctx.lineTo(gx, height)
      ctx.moveTo(0, gy)
      ctx.lineTo(width, gy)
      ctx.stroke()
    }
    // The origin is the only grid line with a meaning: the library average.
    const [ox] = screen({ id: '', x: 0, y: 0, cluster: 0 })
    const [, oy] = screen({ id: '', x: 0, y: 0, cluster: 0 })
    ctx.strokeStyle = 'rgba(148,163,184,0.18)'
    ctx.beginPath()
    ctx.moveTo(ox, 0)
    ctx.lineTo(ox, height)
    ctx.moveTo(0, oy)
    ctx.lineTo(width, oy)
    ctx.stroke()
  }

  function drawPoints(ctx: CanvasRenderingContext2D) {
    if (!data) return
    const radius = lowZoom ? 1.7 : Math.max(1.6, Math.min(4.5, 2.2 * Math.sqrt(zoom)))
    const focusActive = selected !== null
    // Below the zoom threshold, alpha accumulation reads as density: single
    // points stay faint, while a cluster of overlapping points becomes solid.
    // Above it, the points are far enough apart to draw at full strength.
    const baseAlpha = focusActive ? (lowZoom ? 0.16 : 0.18) : lowZoom ? 0.32 : 0.55
    const matchAlpha = focusActive ? (lowZoom ? 0.22 : 0.25) : lowZoom ? 0.85 : 0.9
    // Two passes so search matches sit above the unfiltered cloud without
    // allocating a second array.
    for (const p of data.points) {
      if (isFocus(p) || isMatch(p)) continue
      drawPoint(ctx, p, radius, baseAlpha)
    }
    for (const p of data.points) {
      if (isFocus(p) || !isMatch(p)) continue
      drawPoint(ctx, p, radius, matchAlpha)
    }
  }

  function drawFocus(ctx: CanvasRenderingContext2D) {
    if (!data) return
    const radius = Math.max(1.6, Math.min(4.5, 2.2 * Math.sqrt(zoom)))
    for (const p of data.points) {
      if (!neighbours.has(p.id)) continue
      drawPoint(ctx, p, radius + 1.2, 0.95)
    }
    const sel = selected
    if (sel) {
      drawPoint(ctx, sel, radius + 2.5, 1)
      const [sx, sy] = screen(sel)
      ctx.globalAlpha = 1
      ctx.strokeStyle = 'rgba(255,255,255,0.9)'
      ctx.lineWidth = 1.5
      ctx.beginPath()
      ctx.arc(sx, sy, radius + 6, 0, Math.PI * 2)
      ctx.stroke()
    }
  }

  function drawPoint(
    ctx: CanvasRenderingContext2D,
    p: ExplorePoint,
    radius: number,
    alpha: number,
  ) {
    const [sx, sy] = screen(p)
    if (sx < -20 || sy < -20 || sx > width + 20 || sy > height + 20) return
    ctx.globalAlpha = alpha
    ctx.fillStyle = selected?.id === p.id ? '#ffffff' : colourFor(p)
    ctx.beginPath()
    ctx.arc(sx, sy, radius, 0, Math.PI * 2)
    ctx.fill()
    ctx.globalAlpha = 1
  }

  function drawNeighbourLines(ctx: CanvasRenderingContext2D) {
    const sel = selected
    if (!sel || neighbours.size === 0 || !data) return
    const [sx, sy] = screen(sel)
    ctx.strokeStyle = 'rgba(45,212,191,0.32)'
    ctx.lineWidth = 1
    for (const p of data.points) {
      if (!neighbours.has(p.id)) continue
      const [nx, ny] = screen(p)
      ctx.beginPath()
      ctx.moveTo(sx, sy)
      ctx.lineTo(nx, ny)
      ctx.stroke()
    }
  }

  function drawHoverRing(ctx: CanvasRenderingContext2D, p: ExplorePoint) {
    const [sx, sy] = screen(p)
    ctx.strokeStyle = 'rgba(255,255,255,0.8)'
    ctx.lineWidth = 1
    ctx.beginPath()
    ctx.arc(sx, sy, Math.max(6, Math.min(10, 5 + zoom)), 0, Math.PI * 2)
    ctx.stroke()
  }

  function drawTrackLabels(ctx: CanvasRenderingContext2D) {
    if (!data || zoom < 2.5) return
    const placed: Array<{ x: number; y: number; w: number; h: number }> = []
    ctx.font = '11px ui-sans-serif, system-ui, sans-serif'
    ctx.textBaseline = 'alphabetic'
    // Focus and search hits first, then the points nearest the viewport
    // centre: at high zoom those are the ones the reader is looking at.
    const focus = data.points
      .filter((p) => labelPriority(p) > 1)
      .sort((a, b) => labelPriority(b) - labelPriority(a))
    const rest = data.points
      .filter((p) => labelPriority(p) === 1)
      .sort((a, b) => distanceToCentre(a) - distanceToCentre(b))
    const ordered = [...focus, ...rest]
    const limit = width < 640 ? 16 : 28
    let drawn = 0
    for (const p of ordered) {
      if (drawn >= limit) break
      const [sx, sy] = screen(p)
      if (sx < 0 || sy < 0 || sx > width || sy > height) continue
      const title = p.title ?? ''
      if (!title) continue
      const text = title.length > 34 ? `${title.slice(0, 33)}…` : title
      const w = ctx.measureText(text).width
      const box = { x: sx + 6, y: sy - 16, w, h: 13 }
      if (box.x + box.w > width - 4 || box.y < 0) continue
      if (placed.some((q) => overlaps(box, q))) continue
      placed.push(box)
      ctx.lineWidth = 3
      ctx.strokeStyle = 'rgba(13,17,23,0.82)'
      ctx.strokeText(text, box.x, sy - 5)
      ctx.fillStyle = labelPriority(p) > 2 ? 'rgba(230,237,243,0.95)' : 'rgba(203,213,225,0.8)'
      ctx.fillText(text, box.x, sy - 5)
      drawn++
    }
  }

  function labelPriority(p: ExplorePoint): number {
    if (selected?.id === p.id) return 4
    if (neighbours.has(p.id)) return 3
    if (matches?.has(p.id)) return 2
    return 1
  }

  function distanceToCentre(p: ExplorePoint): number {
    const [sx, sy] = screen(p)
    return Math.hypot(sx - width / 2, sy - height / 2)
  }

  function isMatch(p: ExplorePoint) {
    return !matches || matches.has(p.id)
  }

  function isFocus(p: ExplorePoint) {
    return selected?.id === p.id || neighbours.has(p.id)
  }

  function clusterGroups(): Array<{ id: number; points: ExplorePoint[] }> {
    if (!data) return []
    const map = new Map<number, ExplorePoint[]>()
    for (const p of data.points) {
      const group = map.get(p.cluster)
      if (group) group.push(p)
      else map.set(p.cluster, [p])
    }
    return [...map.entries()]
      .map(([id, points]) => ({ id, points }))
      .sort((a, b) => b.points.length - a.points.length || a.id - b.id)
  }

  function drawClusterHulls(
    ctx: CanvasRenderingContext2D,
    groups: Array<{ id: number; points: ExplorePoint[] }>,
  ) {
    for (const group of groups) {
      if (group.points.length < 3) continue
      const pts = group.points.map((p) => screen(p))
      const hull = convexHull(pts)
      if (hull.length < 3) continue
      ctx.beginPath()
      ctx.moveTo(hull[0][0], hull[0][1])
      for (let i = 1; i < hull.length; i++) ctx.lineTo(hull[i][0], hull[i][1])
      ctx.closePath()
      ctx.globalAlpha = 0.035
      ctx.fillStyle = clusterColour(group.id)
      ctx.fill()
      ctx.globalAlpha = 0.2
      ctx.strokeStyle = clusterColour(group.id)
      ctx.lineWidth = 1
      ctx.stroke()
      ctx.globalAlpha = 1
    }
  }

  function drawClusterLabels(
    ctx: CanvasRenderingContext2D,
    groups: Array<{ id: number; points: ExplorePoint[] }>,
  ) {
    if (!data) return
    const placed: Array<{ x: number; y: number; w: number; h: number }> = []
    ctx.font = '600 12px ui-sans-serif, system-ui, sans-serif'
    ctx.textAlign = 'center'
    ctx.textBaseline = 'middle'
    const maxLabels = width < 640 ? 5 : groups.length
    let drawn = 0
    for (const group of groups) {
      if (group.points.length < 3) continue
      let sx = 0
      let sy = 0
      for (const p of group.points) {
        const [x, y] = screen(p)
        sx += x
        sy += y
      }
      sx /= group.points.length
      sy /= group.points.length
      if (sx < 8 || sx > width - 8 || sy < 8 || sy > height - 8) continue

      const raw = data.clusters.find((c) => c.id === group.id)?.label ?? `Cluster ${group.id + 1}`
      const maxChars = width < 640 ? 18 : 42
      const label = raw.length > maxChars ? `${raw.slice(0, maxChars - 1)}…` : raw
      const w = ctx.measureText(label).width

      // Every cluster gets a marker, even when its text does not fit.
      const canLabel =
        drawn < maxLabels &&
        sx - w / 2 - 9 >= 4 &&
        sx + w / 2 <= width - 4 &&
        !placed.some((q) =>
          overlaps({ x: sx - w / 2 - 5, y: sy - 8, w: w + 10, h: 16 }, q),
        )
      if (!canLabel) {
        ctx.globalAlpha = 1
        ctx.beginPath()
        ctx.arc(sx, sy, 4, 0, Math.PI * 2)
        ctx.fillStyle = clusterColour(group.id)
        ctx.fill()
        continue
      }

      const box = { x: sx - w / 2 - 5, y: sy - 8, w: w + 10, h: 16 }
      placed.push(box)
      const dotX = sx - w / 2 - 9
      ctx.globalAlpha = 1
      ctx.beginPath()
      ctx.arc(dotX, sy, 3.5, 0, Math.PI * 2)
      ctx.fillStyle = clusterColour(group.id)
      ctx.fill()
      ctx.lineWidth = 3
      ctx.strokeStyle = 'rgba(13,17,23,0.8)'
      ctx.strokeText(label, sx, sy)
      ctx.fillStyle = 'rgba(230,237,243,0.8)'
      ctx.fillText(label, sx, sy)
      drawn++
    }
    ctx.textAlign = 'start'
    ctx.textBaseline = 'alphabetic'
  }

  function overlaps(
    a: { x: number; y: number; w: number; h: number },
    b: { x: number; y: number; w: number; h: number },
  ) {
    return a.x < b.x + b.w && a.x + a.w > b.x && a.y < b.y + b.h && a.y + a.h > b.y
  }

  // Andrew's monotone chain. Screen coordinates are enough; the hull is only
  // a visual region, not a geometric promise.
  function convexHull(points: Array<[number, number]>): Array<[number, number]> {
    if (points.length < 3) return points
    const pts = [...points].sort((a, b) => a[0] - b[0] || a[1] - b[1])
    const cross = (o: [number, number], a: [number, number], b: [number, number]) =>
      (a[0] - o[0]) * (b[1] - o[1]) - (a[1] - o[1]) * (b[0] - o[0])
    const lower: Array<[number, number]> = []
    for (const p of pts) {
      while (lower.length >= 2 && cross(lower[lower.length - 2], lower[lower.length - 1], p) <= 0) {
        lower.pop()
      }
      lower.push(p)
    }
    const upper: Array<[number, number]> = []
    for (let i = pts.length - 1; i >= 0; i--) {
      const p = pts[i]
      while (upper.length >= 2 && cross(upper[upper.length - 2], upper[upper.length - 1], p) <= 0) {
        upper.pop()
      }
      upper.push(p)
    }
    lower.pop()
    upper.pop()
    return lower.concat(upper)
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

  function genreKey(genre?: string): string {
    if (!genre) return ''
    return genre.split(/[,;/]/)[0].trim()
  }

  function axisHint(axis: ExploreAxis | undefined, fallback: string): string {
    if (!axis?.label) return fallback
    const direction = (axis.correlation ?? 0) >= 0 ? 'more' : 'less'
    return `${direction} ${axis.label}`
  }

  function clamp(v: number, lo: number, hi: number) {
    return Math.max(lo, Math.min(hi, v))
  }
</script>

<div class="mx-auto flex h-full w-full max-w-[1600px] flex-col px-4 py-4 sm:px-6">
  <header class="mb-3 flex flex-wrap items-end justify-between gap-3">
    <div>
      <h1 id="page-title" tabindex="-1" class="text-xl font-semibold tracking-tight text-ink outline-none sm:text-2xl">
        Acoustic map
      </h1>
      {#if data}
        <p class="mt-1 text-sm text-ink-dim">
          {data.plotted.toLocaleString()} of {data.total.toLocaleString()} tracks ·
          {data.space === 'embedding' ? 'CLAP embedding' : 'acoustic features'} ·
          PC1 {explainedX}% · PC2 {explainedY}%
          {data.cached ? '· cached' : ''}
        </p>
        <p class="mt-1 text-[11px] text-ink-faint">
          A lossy 2D view: nearby points are usually similar, but distance is not exact.
          <span class="hidden sm:inline">Axes: → {axisXHint} · ↑ {axisYHint}.</span>
        </p>
      {:else}
        <p class="mt-1 text-sm text-ink-dim">
          A lossy 2D projection of the analysis vectors: nearby points are usually similar.
        </p>
      {/if}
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
          <option value="cluster">Cluster</option>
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
    <div class="relative flex min-h-0 flex-1 flex-col gap-3 lg:flex-row">
      {#if !showList}
        <div class="flex min-h-[300px] flex-1 flex-col lg:min-h-0">
          <div bind:this={wrap} class="relative min-h-[300px] flex-1 overflow-hidden rounded-xl border border-line bg-surface-1/40 lg:min-h-[440px]">
            <button
              type="button"
              aria-label="Acoustic map. Click a point to select a track; arrow keys pan, plus and minus zoom, Enter selects the nearest point."
              class="relative block h-full w-full cursor-crosshair touch-none focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
              onwheel={onWheel}
              onpointerdown={onPointerDown}
              onpointermove={onPointerMove}
              onpointerup={onPointerUp}
              onpointercancel={onPointerCancel}
              onpointerleave={() => {
                if (!dragging) hover = null
              }}
              onkeydown={onKeyDown}
            >
              <canvas bind:this={canvas} class="pointer-events-none h-full w-full" aria-hidden="true"></canvas>
            </button>

            <!-- Keyboard/touch equivalents of the gestures, and the selection control. -->
            <div class="absolute bottom-2 right-2 flex flex-wrap items-center justify-end gap-1">
              <button
                type="button"
                onclick={() => zoomAt(width / 2, height / 2, zoom * 1.25)}
                class="grid h-8 w-8 place-items-center rounded-lg border border-line bg-surface-0/80 text-ink-dim hover:text-ink"
                aria-label="Zoom in"
              >+</button>
              <button
                type="button"
                onclick={() => zoomAt(width / 2, height / 2, zoom / 1.25)}
                class="grid h-8 w-8 place-items-center rounded-lg border border-line bg-surface-0/80 text-ink-dim hover:text-ink"
                aria-label="Zoom out"
              >−</button>
              <button
                type="button"
                onclick={fitView}
                class="rounded-lg border border-line bg-surface-0/80 px-2 py-1.5 text-[11px] text-ink-dim hover:text-ink"
              >Fit</button>
              {#if selected}
                <button
                  type="button"
                  onclick={focusSelected}
                  class="rounded-lg border border-line bg-surface-0/80 px-2 py-1.5 text-[11px] text-ink-dim hover:text-ink"
                >Focus</button>
                <button
                  type="button"
                  onclick={() => void select(null)}
                  class="rounded-lg border border-line bg-surface-0/80 px-2 py-1.5 text-[11px] text-ink-dim hover:text-ink"
                >Clear</button>
              {/if}
            </div>

            {#if hover && hover.id !== selected?.id && !dragging}
              <div
                class="pointer-events-none absolute z-10 max-w-[236px] rounded-lg border border-line bg-surface-0/95 px-2.5 py-1.5 text-[11px] shadow-lg"
                style="left: {tooltipLeft}px; top: {tooltipTop}px"
              >
                <p class="truncate font-medium text-ink">{hover.title}</p>
                <p class="truncate text-ink-dim">{hover.artist}</p>
                <p class="mt-0.5 truncate text-[10px] text-ink-faint">
                  {hover.genre ?? 'no genre'}{hover.key ? ` · ${hover.key}` : ''}{hover.energy != null
                    ? ` · ${Math.round(hover.energy * 100)}% energy`
                    : ''}
                </p>
              </div>
            {/if}

            <div class="pointer-events-none absolute bottom-2 left-3 hidden text-[10px] text-ink-dim sm:block">
              scroll to zoom · drag to pan · click a point
            </div>
          </div>

          {#if colour === 'cluster' || colour === 'genre' || colour === 'energy'}
            <div class="mt-2 hidden flex-wrap gap-x-3 gap-y-1 text-[11px] text-ink-dim lg:flex">
              {#each legend as item}
                <span class="inline-flex items-center gap-1">
                  <i class="h-2 w-2 rounded-full" style:background={item.colour}></i>{item.label}
                </span>
              {/each}
            </div>
          {:else}
            <p class="mt-2 text-[11px] text-ink-faint">Camelot hue, minor darker.</p>
          {/if}
        </div>
      {:else}
        <div class="min-h-0 flex-1 overflow-y-auto rounded-xl border border-line bg-surface-1/40">
          {#if listed.length === 0}
            <p class="px-4 py-10 text-center text-sm text-ink-dim">
              {matches ? 'No tracks match that filter.' : 'No tracks to list.'}
            </p>
          {:else}
            <p class="border-b border-line/40 px-3 py-2 text-[11px] text-ink-dim">
              {#if matches}
                {matches.size} match{matches.size === 1 ? '' : 'es'}
              {:else}
                {data.plotted.toLocaleString()} tracks
              {/if}
              {#if listed.length < (matches?.size ?? data.plotted)}
                · showing the first {listed.length} alphabetically
              {/if}
            </p>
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

      {#if selected && !showList}
        <div
          class="flex items-center gap-3 rounded-xl border border-line bg-surface-0/95 p-2.5 lg:hidden"
          role="region"
          aria-label="Selected track"
        >
          <div class="h-14 w-14 shrink-0 overflow-hidden rounded-lg ring-1 ring-line">
            <Cover id={selected.albumId} size={160} rounded="rounded-none" alt={selected.title ?? ''} />
          </div>
          <div class="min-w-0 flex-1">
            <p class="truncate text-[10px] uppercase tracking-wide text-accent">
              {selectedCluster ? `Region · ${selectedCluster.label}` : 'Selected track'}
            </p>
            <p class="truncate text-xs font-medium text-ink">{selected.title}</p>
            <p class="truncate text-[11px] text-ink-dim">{selected.artist ?? 'Unknown artist'}</p>
          </div>
          <div class="flex shrink-0 flex-col gap-1">
            <button
              type="button"
              onclick={() => void playSelected('play')}
              disabled={busy}
              class="rounded-lg bg-accent px-3 py-1.5 text-[11px] font-medium text-surface-0 disabled:opacity-40"
            >Play</button>
            <a
              href="/tracks/{selected.id}"
              onclick={(e) => followLink(e, `/tracks/${selected!.id}`)}
              class="rounded-lg border border-line px-3 py-1.5 text-center text-[11px] text-ink-dim hover:border-accent/40 hover:text-accent"
            >Details</a>
          </div>
        </div>

        <aside
          class="hidden w-full shrink-0 rounded-xl border border-line bg-surface-0/95 p-3 shadow-xl lg:block lg:w-72"
          aria-label="Selected track"
        >
          <div class="mb-2 flex items-start justify-between gap-2">
            <p class="min-w-0 truncate text-[11px] uppercase tracking-wide text-accent">
              {selectedCluster ? `Region · ${selectedCluster.label}` : 'Selected track'}
            </p>
            <button
              type="button"
              onclick={() => void select(null)}
              class="-mr-1 -mt-1 rounded px-1 text-ink-dim hover:text-ink"
              aria-label="Close selected track"
            >×</button>
          </div>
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
            <p class="mt-2 text-[10px] text-accent">
              {neighbours.size} neighbours in the {space === 'embedding' ? 'embedding' : 'acoustic'} space
            </p>
          {/if}
        </aside>
      {/if}
    </div>
  {/if}
</div>
