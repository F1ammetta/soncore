import { api, coverUrl, reportPlayback, scrobble, streamUrl, type Track } from './api'
import { applyAmbient } from './ambient'

export type RepeatMode = 'off' | 'all' | 'one'
export type Quality = 'direct' | 'opus160' | 'opus96'

const STORAGE_KEY = 'soncore.player'

/**
 * The single audio owner for the app.
 *
 * <audio> is created lazily in the browser; `<audio>` is the only thing that
 * produces sound, and this class is the only thing that touches it.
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
  error = $state<string | null>(null)

  current = $derived(this.index >= 0 ? (this.queue[this.index] ?? null) : null)

  private el: HTMLAudioElement | null = null
  private loadToken = 0
  // The play that has already been reported as stopped, so one play is not
  // counted twice (ended + next + load all want to report it).
  private finishedToken = -1

  private ensure(): HTMLAudioElement {
    if (this.el) return this.el
    const el = new Audio()
    el.preload = 'auto'
    el.volume = this.volume
    el.muted = this.muted

    el.addEventListener('timeupdate', () => {
      this.position = el.currentTime
    })
    el.addEventListener('durationchange', () => {
      this.duration = Number.isFinite(el.duration) ? el.duration : 0
    })
    el.addEventListener('progress', () => this.refreshBuffered())
    el.addEventListener('play', () => (this.playing = true))
    el.addEventListener('pause', () => {
      this.playing = false
      // A pause keeps the play open; only the position is reported.
      const track = this.current
      if (track && !el.ended) {
        void reportPlayback(track.id, el.currentTime * 1000, 'paused').catch(() => {})
      }
    })
    el.addEventListener('ended', () => this.onEnded())
    el.addEventListener('error', () => {
      if (!el.src) return
      this.error = 'Could not play this track'
      this.playing = false
    })

    this.el = el
    this.installMediaSession()
    return el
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

  // ---------------------------------------------------------------- transport

  playTrack(track: Track, queue?: Track[]): void {
    this.finishPlayback()
    if (queue && queue.length > 0) {
      const i = queue.findIndex((t) => t.id === track.id)
      this.queue = queue
      this.index = i >= 0 ? i : 0
    } else {
      this.queue = [track]
      this.index = 0
    }
    this.load()
  }

  setQueue(tracks: Track[], start = 0): void {
    if (tracks.length === 0) return
    this.finishPlayback()
    this.queue = tracks
    this.index = Math.min(Math.max(0, start), tracks.length - 1)
    this.load()
  }

  toggle(): void {
    const el = this.ensure()
    if (!this.current) return
    if (!el.src) {
      this.load()
      return
    }
    if (el.paused) void el.play().catch(() => {})
    else el.pause()
  }

  next(fromEnded = false): void {
    if (this.queue.length === 0) return
    this.finishPlayback(fromEnded)
    if (fromEnded && this.repeat === 'one') {
      this.seek(0)
      void this.el?.play().catch(() => {})
      return
    }
    let next = this.index + 1
    if (this.shuffle && this.queue.length > 1) {
      do {
        next = Math.floor(Math.random() * this.queue.length)
      } while (next === this.index)
    }
    if (next >= this.queue.length) {
      if (this.repeat === 'off' && fromEnded) {
        this.playing = false
        return
      }
      next = 0
    }
    this.index = next
    this.load()
  }

  jumpTo(index: number): void {
    if (index < 0 || index >= this.queue.length) return
    this.finishPlayback()
    this.index = index
    this.load()
  }

  prev(): void {
    if (this.queue.length === 0) return
    this.finishPlayback()
    if ((this.el?.currentTime ?? 0) > 3) {
      this.seek(0)
      return
    }
    this.index = (this.index - 1 + this.queue.length) % this.queue.length
    this.load()
  }

  seek(seconds: number): void {
    const el = this.ensure()
    if (!Number.isFinite(el.duration) || el.duration <= 0) return
    el.currentTime = Math.max(0, Math.min(el.duration - 0.25, seconds))
    this.position = el.currentTime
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
    // Reload at the same position; changing quality mid-track otherwise keeps
    // the old stream.
    if (this.current && this.el?.src) {
      const at = this.el.currentTime
      this.load(at)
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

  private load(startAt = 0): void {
    const track = this.current
    const el = this.ensure()
    if (!track) return

    this.loadToken++
    const token = this.loadToken
    this.error = null
    this.position = startAt
    this.duration = track.durationMs / 1000
    this.buffered = 0

    el.src = streamUrl(track.id, this.quality)
    el.load()
    if (startAt > 0) {
      el.addEventListener(
        'loadedmetadata',
        () => {
          if (this.loadToken === token) el.currentTime = startAt
        },
        { once: true },
      )
    }
    void el.play().catch(() => {})

    this.updateMediaSession(track)
    void applyAmbient(coverUrl(track.albumId, 160))
    this.persist()

    // Start-of-play scrobble (submission=false), once per track load.
    void scrobble(track.id, false).catch(() => {})
  }

  private onEnded(): void {
    this.finishPlayback(true)
    this.next(true)
  }

  /**
   * Reports the current play as stopped, with its real position. This is the
   * canonical history event: completion ratio and skip detection come from
   * `positionMs`, not from a bare scrobble.
   */
  private finishPlayback(complete = false): void {
    const track = this.current
    const el = this.el
    if (!track || !el || !el.src) return
    if (this.finishedToken === this.loadToken) return
    this.finishedToken = this.loadToken

    const seconds = complete && el.duration > 0 ? el.duration : el.currentTime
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

  restore(): void {
    try {
      const raw = localStorage.getItem(STORAGE_KEY)
      if (!raw) return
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
    } catch {
      /* ignore */
    }
  }
}

export const player = new Player()
