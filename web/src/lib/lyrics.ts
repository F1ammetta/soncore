import type { LyricsLine } from './api'

/**
 * The line that should be highlighted at `positionMs`.
 *
 * `offsetMs` is the listener's nudge: positive means "the lyrics run early",
 * so we look further ahead in the file. Returns -1 before the first line.
 */
export function activeLineIndex(
  lines: LyricsLine[],
  positionMs: number,
  offsetMs = 0,
): number {
  if (lines.length === 0) return -1
  const ms = positionMs + offsetMs
  let idx = -1
  for (let i = 0; i < lines.length; i++) {
    if (lines[i].start <= ms) idx = i
    else break
  }
  return idx
}

/** Seconds at which clicking a line should seek, accounting for the nudge. */
export function seekSecondsForLine(line: LyricsLine, offsetMs = 0): number {
  return Math.max(0, (line.start - offsetMs) / 1000)
}

/** The offset chip label, e.g. "+0.5s" or "0.0s". */
export function formatOffset(offsetMs: number): string {
  const seconds = offsetMs / 1000
  return `${seconds > 0 ? '+' : ''}${seconds.toFixed(1)}s`
}
