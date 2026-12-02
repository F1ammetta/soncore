import type { Album, PlaybackEvent, Recommendation, VibeResponse } from './api'

/** The last built preview, kept across in-app navigation (the URL keeps the prompt). */
export const vibeState = $state<{
  prompt: string
  result: VibeResponse | null
  builtAt: number
}>({ prompt: '', result: null, builtAt: 0 })

export function clearVibe(): void {
  vibeState.prompt = ''
  vibeState.result = null
  vibeState.builtAt = 0
}

type Cached<T> = { at: number; data: T }

/**
 * Short-lived shelf cache. Navigating back to Home within a minute reuses the
 * recommendation cards, history and new albums instead of refetching them;
 * long enough to feel instant, short enough that a new listen shows up.
 */
export const homeCache = $state<{
  recs?: Cached<Recommendation[]>
  recent?: Cached<PlaybackEvent[]>
  fresh?: Cached<Album[]>
}>({})

const MAX_AGE_MS = 60_000

/** The cached value, or null when it is missing or older than the TTL. */
export function cached<T>(entry: Cached<T> | undefined): T | null {
  if (!entry) return null
  return Date.now() - entry.at <= MAX_AGE_MS ? entry.data : null
}
