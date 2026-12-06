import {
  coverUrl,
  reportPlayback,
  scrobble,
  streamUrl,
  subsonic,
  type Track,
} from './api'
import { applyAmbient } from './ambient'
import { indexAfterRemove, moveItem, nextIndex, removeItem, trackedIndex } from './queue'
import { toast } from './toast.svelte'

export type RepeatMode = 'off' | 'all' | 'one'
export type Quality = 'direct' | 'opus160' | 'opus96'

const STORAGE_KEY = 'soncore.player'
const QUEUE_KEY = 'soncore.queue'

/**
 * The single audio owner for the app.
 *
 * One <audio> element, one place that scrobbles and reports playback, one
 * place that owns the queue. Everything else reads this object.
 */
class Player {
  queue = $state<Track[]>([])
  index = $state(-1)
  playing = $state(false)
  position = $state(0)
  duration = $state(0)
  buffered = $state(0)
  volume = $state(0.8)
  muted = $state(false)
  shuffle = $state(false)
  repeat = $state<RepeatMode>('off')
  quality = $state<Quality>('direct')
  queueOpen = $state(false)
  restoring = $state(false)
  error = $state<string | null>(null)

  current = $derived(this.index >= 0 ? (this.queue[this.index] ?? null) : null)
  progress = $derived(this.duration > 0 ? Math.min(1, this.position / this.duration) : 0)
  hasNext = $derived(this.index >= 0 && (this.index < this.queue.length - 1 || this.repeat !== 'off'))

  private el: HTMLAudioElement | null = null
  private loadToken = 0
  /** The play already reported as stopped, so one listen is not counted twice. */
  private finishedToken = -1
  private retried = false
  private queueSaveTimer: ReturnType<typeof setTimeout> | null = null
  private rafId: number | null = null
  private lastRafPosition = 0
  /** Seconds already skipped by a server-side transcode offset. */
  private streamOffset = 0

  // ---------------------------------------------------------------- plumbing

  private ensure(): HTMLAudioElement {
    if (this.el) return this.el
    const el = new Audio()
    el.preload = 'auto'
    el.volume = this.volume
    el.muted = this.muted

    el.addEventListener('timeupdate', () => {
      this.position = this.streamOffset + el.currentTime
    })
    el.addEventListener('play', () => this.startTicker())
    el.addEventListener('pause', () => this.stopTicker())
    el.addEventListener('ended', () => this.stopTicker())
    el.addEventListener('durationchange', () => {
      // A live ffmpeg stream has no Content-Length, so el.duration is
      // Infinity. Keep the track's real duration for the seek bar instead of
      // collapsing it to zero.
      if (Number.isFinite(el.duration) && el.duration > 0) {
        this.duration = el.duration
      } else if (this.current) {
        this.duration = this.current.durationMs / 1000
      }
    })
    el.addEventListener('progress', () => this.refreshBuffered())
    el.addEventListener('play', () => {
      this.playing = true
    })
    el.addEventListener('pause', () => {
      this.playing = false
      // A pause keeps the listen open; only the position is reported.
      const track = this.current
      if (track && !el.ended) {
        void reportPlayback(track.id, (this.streamOffset + el.currentTime) * 1000, 'paused').catch(() => {})
      }
    })
    el.addEventListener('ended', () => this.onEnded())
    el.addEventListener('error', () => this.onAudioError())

    this.el = el
    this.installMediaSession()
    return el
  }

  /**
   * Position updates at ~60 Hz while playing. `timeupdate` fires at ~4 Hz,
   * which made lyric highlighting lag the vocal by up to 250 ms.
   */
  private startTicker(): void {
    if (this.rafId != null || typeof requestAnimationFrame === 'undefined') return
    const tick = () => {
      const el = this.el
      if (!el || el.paused) {
        this.rafId = null
        return
      }
      if (Math.abs(el.currentTime - this.lastRafPosition) >= 0.03) {
        this.lastRafPosition = el.currentTime
        this.position = this.streamOffset + el.currentTime
      }
      this.rafId = requestAnimationFrame(tick)
    }
    this.rafId = requestAnimationFrame(tick)
  }

  private stopTicker(): void {
    if (this.rafId != null) cancelAnimationFrame(this.rafId)
    this.rafId = null
  }

  private refreshBuffered(): void {
    const el = this.el
    if (!el || el.buffered.length === 0) {
      this.buffered = 0
      return
    }
    let end = 0
    for (let i = 0; i < el.buffered.length; i++) end = Math.max(end, el.buffered.end(i))
    this.buffered = end
  }

  private onAudioError(): void {
    const el = this.el
    if (!el?.src) return
    const at = this.position
    if (!this.retried) {
      // One silent retry covers a dropped TLS connection or a rotated stream.
      this.retried = true
      this.load(at, { autoplay: this.playing || !el.paused })
      return
    }
    this.error = 'Could not play this track'
    this.playing = false
    const title = this.current?.title
    toast.error(title ? `Could not play “${title}”` : 'Could not play this track')
    if (this.queue.length > 1) setTimeout(() => this.next(), 1200)
  }

  // ---------------------------------------------------------------- transport

  playTrack(track: Track, queue?: Track[]): void {
    this.finishPlayback()
    this.retried = false
    if (queue && queue.length > 0) {
      const i = queue.findIndex((t) => t.id === track.id)
      this.queue = queue
      this.index = i >= 0 ? i : 0
    } else {
      this.queue = [track]
      this.index = 0
    }
    this.load(0, { autoplay: true })
  }

  /**
   * Resume one track at a saved position. Used by the home page's continue
   * card, which knows how far the last listen got.
   */
  playResume(track: Track, positionMs: number): void {
    this.finishPlayback()
    this.retried = false
    this.queue = [track]
    this.index = 0
    this.load(Math.max(0, positionMs / 1000), { autoplay: true })
  }

  setQueue(tracks: Track[], start = 0): void {
    if (tracks.length === 0) return
    this.finishPlayback()
    this.retried = false
    this.queue = tracks
    this.index = Math.min(Math.max(0, start), tracks.length - 1)
    this.load(0, { autoplay: true })
  }

  /** Play next: insert directly after the current track. */
  playNext(track: Track): void {
    if (!this.current) {
      this.playTrack(track)
      return
    }
    const queue = [...this.queue]
    queue.splice(this.index + 1, 0, track)
    this.queue = queue
    this.persistQueue()
    toast.success(`“${track.title}” plays next`)
  }

  /** Add to the end of the queue without interrupting playback. */
  enqueue(track: Track): void {
    if (!this.current) {
      this.playTrack(track)
      return
    }
    this.queue = [...this.queue, track]
    this.persistQueue()
    toast.success(`“${track.title}” added to the queue`)
  }

  enqueueMany(tracks: Track[]): void {
    if (tracks.length === 0) return
    if (!this.current) {
      this.setQueue(tracks, 0)
      return
    }
    this.queue = [...this.queue, ...tracks]
    this.persistQueue()
    toast.success(`${tracks.length} tracks added to the queue`)
  }

  removeAt(index: number): void {
    if (index < 0 || index >= this.queue.length) return
    const next = removeItem(this.queue, index)
    if (next.length === 0) {
      this.clearQueue()
      return
    }
    const wasCurrent = index === this.index
    this.queue = next
    this.index = indexAfterRemove(this.index, index, next.length)
    if (wasCurrent) {
      this.load(0, { autoplay: this.playing })
      return
    }
    this.persistQueue()
  }

  move(from: number, to: number): void {
    this.queue = moveItem(this.queue, from, to)
    this.index = trackedIndex(this.index, from, to)
    this.persistQueue()
  }

  clearQueue(): void {
    this.finishPlayback()
    const el = this.el
    if (el) {
      el.pause()
      el.removeAttribute('src')
      el.load()
    }
    this.queue = []
    this.index = -1
    this.playing = false
    this.position = 0
    this.duration = 0
    this.buffered = 0
    this.persistQueue()
  }

  toggle(): void {
    const el = this.ensure()
    if (!this.current) return
    if (!el.src) {
      this.load(0, { autoplay: true })
      return
    }
    if (el.paused) void el.play().catch(() => {})
    else el.pause()
  }

  next(fromEnded = false): void {
    if (this.queue.length === 0) return
    this.finishPlayback(fromEnded)
    if (fromEnded && this.repeat === 'one') {
      // A new listen: clear the finished token and report the start, or every
      // repeat after the first is silently swallowed.
      this.finishedToken = -1
      this.seek(0)
      void this.el?.play().catch(() => {})
      // Direct play seeks in place, so the new listen needs its own start
      // ping; a transcode reload already sent one.
      if (this.quality === 'direct' && this.current) {
        void scrobble(this.current.id, false).catch(() => {})
      }
      return
    }
    const next = nextIndex(this.index, this.queue.length, {
      shuffle: this.shuffle,
      repeat: this.repeat,
      fromEnded,
    })
    if (next < 0) {
      this.playing = false
      return
    }
    this.index = next
    this.load(0, { autoplay: true })
  }

  jumpTo(index: number): void {
    if (index < 0 || index >= this.queue.length) return
    this.finishPlayback()
    this.index = index
    this.load(0, { autoplay: true })
  }

  prev(): void {
    if (this.queue.length === 0) return
    // Restarting a track is a new listen: close the current one, then let the
    // restarted play open a fresh event instead of being swallowed by
    // finishedToken.
    this.finishPlayback()
    if (this.position > 3) {
      this.finishedToken = -1
      this.seek(0)
      void this.el?.play().catch(() => {})
      if (this.quality === 'direct' && this.current) {
        void scrobble(this.current.id, false).catch(() => {})
      }
      return
    }
    this.index = (this.index - 1 + this.queue.length) % this.queue.length
    this.load(0, { autoplay: true })
  }

  seek(seconds: number): void {
    const el = this.ensure()
    // A transcoded stream has no byte ranges: seek by reloading with the
    // server-side `offset` parameter. Direct play seeks in place.
    if (this.quality !== 'direct') {
      this.load(seconds, { autoplay: !el.paused })
      return
    }
    const duration = Number.isFinite(el.duration) && el.duration > 0
      ? el.duration
      : (this.current?.durationMs ?? 0) / 1000
    if (duration <= 0) return
    el.currentTime = Math.max(0, Math.min(duration - 0.25, seconds))
    this.position = el.currentTime
    if ('mediaSession' in navigator && navigator.mediaSession.setPositionState) {
      navigator.mediaSession.setPositionState({
        duration,
        position: el.currentTime,
        playbackRate: 1,
      })
    }
  }

  setVolume(v: number): void {
    this.volume = Math.min(1, Math.max(0, v))
    if (this.el) this.el.volume = this.volume
    if (this.volume > 0 && this.muted) this.setMuted(false)
    this.persist()
  }

  setMuted(m: boolean): void {
    this.muted = m
    if (this.el) this.el.muted = m
    this.persist()
  }

  setQuality(q: Quality): void {
    if (this.quality === q) return
    this.quality = q
    // Reload at the same position, keeping the paused/playing state: changing
    // quality must never start audio that was paused.
    if (this.current && this.el?.src) {
      this.load(this.position, { autoplay: !this.el.paused })
    }
    this.persist()
  }

  toggleShuffle(): void {
    this.shuffle = !this.shuffle
    this.persist()
  }

  cycleRepeat(): void {
    this.repeat = this.repeat === 'off' ? 'all' : this.repeat === 'all' ? 'one' : 'off'
    this.persist()
  }

  // ----------------------------------------------------------------- loading

  private load(startAt = 0, opts: { autoplay?: boolean } = {}): void {
    const track = this.current
    const el = this.ensure()
    if (!track) return

    this.loadToken++
    const token = this.loadToken
    this.error = null
    this.position = startAt
    this.duration = track.durationMs / 1000
    this.buffered = 0

    // Transcodes seek through the server's offset parameter; direct play seeks
    // in the element. streamOffset keeps position/reporting absolute.
    this.streamOffset = this.quality !== 'direct' ? Math.max(0, startAt) : 0
    el.src = streamUrl(track.id, this.quality, this.streamOffset)
    el.load()
    if (startAt > 0 && this.streamOffset === 0) {
      el.addEventListener(
        'loadedmetadata',
        () => {
          if (this.loadToken === token) el.currentTime = startAt
        },
        { once: true },
      )
    }
    if (opts.autoplay !== false) {
      void el.play().catch(() => {})
    }

    this.updateMediaSession(track)
    void applyAmbient(coverUrl(track.albumId, 160))
    this.persist()
    this.persistQueue()

    // Start-of-play scrobble (submission=false), once per track load.
    if (opts.autoplay !== false) void scrobble(track.id, false).catch(() => {})
  }

  private onEnded(): void {
    this.finishPlayback(true)
    this.next(true)
  }

  /**
   * Reports the current listen as stopped with its real position, which is
   * what makes completion and skip detection meaningful.
   */
  private finishPlayback(complete = false): void {
    const track = this.current
    const el = this.el
    if (!track || !el || !el.src) return
    if (this.finishedToken === this.loadToken) return
    this.finishedToken = this.loadToken

    const total = Number.isFinite(el.duration) && el.duration > 0
      ? el.duration
      : track.durationMs / 1000
    const seconds = complete && total > 0 ? total : this.streamOffset + el.currentTime
    void reportPlayback(track.id, seconds * 1000, 'stopped').catch(() => {})
  }

  // ------------------------------------------------------------ media session

  private installMediaSession(): void {
    if (!('mediaSession' in navigator)) return
    const ms = navigator.mediaSession
    ms.setActionHandler('play', () => this.toggle())
    ms.setActionHandler('pause', () => this.toggle())
    ms.setActionHandler('previoustrack', () => this.prev())
    ms.setActionHandler('nexttrack', () => this.next())
    ms.setActionHandler('seekbackward', (d) => this.seek(this.position - (d.seekOffset ?? 10)))
    ms.setActionHandler('seekforward', (d) => this.seek(this.position + (d.seekOffset ?? 10)))
    ms.setActionHandler('seekto', (d) => {
      if (d.seekTime != null) this.seek(d.seekTime)
    })
  }

  private updateMediaSession(track: Track): void {
    if (!('mediaSession' in navigator)) return
    const art = coverUrl(track.albumId, 512)
    navigator.mediaSession.metadata = new MediaMetadata({
      title: track.title,
      artist: track.artist ?? '',
      album: track.album ?? '',
      artwork: art ? [{ src: art, sizes: '512x512', type: 'image/jpeg' }] : [],
    })
  }

  // --------------------------------------------------------------- persistence

  private persist(): void {
    try {
      localStorage.setItem(
        STORAGE_KEY,
        JSON.stringify({
          volume: this.volume,
          muted: this.muted,
          quality: this.quality,
          shuffle: this.shuffle,
          repeat: this.repeat,
        }),
      )
    } catch {
      /* private mode */
    }
  }

  /** Queue ids are kept locally for instant restore and on the server for clients. */
  private persistQueue(): void {
    if (typeof window === 'undefined') return
    try {
      const ids = this.queue.map((t) => t.id)
      const current = this.current?.id
      localStorage.setItem(QUEUE_KEY, JSON.stringify({ ids, index: this.index }))
      if (this.queueSaveTimer) clearTimeout(this.queueSaveTimer)
      this.queueSaveTimer = setTimeout(() => {
        void subsonic.saveQueue(ids, current, this.position * 1000).catch(() => {})
      }, 1200)
    } catch {
      /* ignore */
    }
  }

  restore(): void {
    try {
      const raw = localStorage.getItem(STORAGE_KEY)
      if (raw) {
        const s = JSON.parse(raw) as Partial<{
          volume: number
          muted: boolean
          quality: Quality
          shuffle: boolean
          repeat: RepeatMode
        }>
        if (typeof s.volume === 'number') this.volume = s.volume
        if (typeof s.muted === 'boolean') this.muted = s.muted
        if (s.quality === 'direct' || s.quality === 'opus160' || s.quality === 'opus96') {
          this.quality = s.quality
        }
        if (typeof s.shuffle === 'boolean') this.shuffle = s.shuffle
        if (s.repeat === 'off' || s.repeat === 'all' || s.repeat === 'one') this.repeat = s.repeat
      }
    } catch {
      /* ignore */
    }
    void this.restoreQueue()
  }

  /**
   * Restore the queue from the server (falling back to the local id list), and
   * resolve the ids into tracks. Nothing plays automatically.
   */
  private async restoreQueue(): Promise<void> {
    let ids: string[] = []
    let index = 0
    try {
      const server = await subsonic.getQueue()
      if (server.ids.length > 0) {
        ids = server.ids
        index = Math.max(0, server.ids.indexOf(server.current ?? ''))
      }
    } catch {
      /* offline */
    }
    if (ids.length === 0) {
      try {
        const local = JSON.parse(localStorage.getItem(QUEUE_KEY) ?? 'null') as
          | { ids?: string[]; index?: number }
          | null
        if (local?.ids?.length) {
          ids = local.ids
          index = local.index ?? 0
        }
      } catch {
        /* ignore */
      }
    }
    if (ids.length === 0) return

    this.restoring = true
    try {
      const resolved = await Promise.allSettled(ids.slice(0, 200).map((id) => subsonic.song(id)))
      const tracks = resolved
        .filter((r): r is PromiseFulfilledResult<Track> => r.status === 'fulfilled')
        .map((r) => r.value)
      if (tracks.length === 0) return
      this.queue = tracks
      this.index = Math.min(index, tracks.length - 1)
      const at = this.queue[this.index]
      if (!at) return
      this.duration = at.durationMs / 1000
      this.updateMediaSession(at)
      void applyAmbient(coverUrl(at.albumId, 160))
    } finally {
      this.restoring = false
    }
  }

  /** Used after signing out: no audio, no stale queue in memory. */
  reset(): void {
    const el = this.el
    if (el) {
      el.pause()
      el.removeAttribute('src')
      el.load()
    }
    this.queue = []
    this.index = -1
    this.playing = false
    this.position = 0
    this.duration = 0
    this.buffered = 0
    this.queueOpen = false
    this.error = null
    try {
      localStorage.removeItem(QUEUE_KEY)
    } catch {
      /* ignore */
    }
  }
}

export const player = new Player()
