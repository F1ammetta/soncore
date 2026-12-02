import type { Track } from './api'

export function fmtTime(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds < 0) seconds = 0
  const total = Math.floor(seconds)
  const h = Math.floor(total / 3600)
  const m = Math.floor((total % 3600) / 60)
  const s = total % 60
  if (h > 0) return `${h}:${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`
  return `${m}:${String(s).padStart(2, '0')}`
}

export function fmtMs(ms: number): string {
  return fmtTime(ms / 1000)
}

/** Short quality label for a track, e.g. "FLAC · 24/96" or "MP3 · 320k". */
export function fmtQuality(track: Track | null | undefined): string {
  if (!track) return ''
  const codec = (track.format || '').toUpperCase() || 'AUDIO'
  // Show the resolution when it is above CD, including high-rate 16-bit
  // material (16/96 exists and the bitrate alone does not say why).
  if (track.bitDepth && (track.bitDepth > 16 || track.sampleRate > 48000)) {
    const khz = Math.round(track.sampleRate / 1000)
    return `${codec} · ${track.bitDepth}/${khz}`
  }
  if (track.bitrate > 0) return `${codec} · ${track.bitrate}k`
  return codec
}

/** The acoustic badge string used on rows and in the dock. */
export function fmtAcoustic(track: Track | null | undefined): string {
  if (!track) return ''
  const parts: string[] = []
  if (track.key) parts.push(track.key)
  if (track.bpm) parts.push(`${Math.round(track.bpm)} BPM`)
  return parts.join(' · ')
}

export function clamp(v: number, lo: number, hi: number): number {
  return Math.min(hi, Math.max(lo, v))
}

export function pct(v: number): number {
  return Math.round(clamp(v, 0, 1) * 100)
}
