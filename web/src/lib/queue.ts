/**
 * Pure queue arithmetic. The player owns the audio element; these functions
 * own the index rules, so they can be tested without a browser.
 */

export type Repeat = 'off' | 'all' | 'one'

/**
 * The index that should play after the current one.
 *
 * `fromEnded` distinguishes "the track finished" (where repeat=one restarts
 * and repeat=off stops at the end) from "the user pressed next" (where the
 * queue always wraps).
 */
export function nextIndex(
  index: number,
  length: number,
  opts: { shuffle: boolean; repeat: Repeat; fromEnded: boolean; random?: () => number },
): number {
  if (length === 0) return -1
  const random = opts.random ?? Math.random
  if (opts.shuffle && length > 1) {
    for (let attempts = 0; attempts < 20; attempts++) {
      const candidate = Math.floor(random() * length) % length
      if (candidate !== index) return candidate
    }
    // A degenerate RNG must not leave playback stuck on the same track.
    return (index + 1) % length
  }
  const next = index + 1
  if (next < length) return next
  if (opts.repeat === 'off' && opts.fromEnded) return -1
  return 0
}

/** Move an item and return a new array. Indices outside the range are ignored. */
export function moveItem<T>(items: T[], from: number, to: number): T[] {
  if (from === to || from < 0 || to < 0 || from >= items.length || to >= items.length) {
    return items.slice()
  }
  const copy = items.slice()
  const [item] = copy.splice(from, 1)
  copy.splice(to, 0, item)
  return copy
}

/** Remove an item and return a new array. */
export function removeItem<T>(items: T[], index: number): T[] {
  if (index < 0 || index >= items.length) return items.slice()
  return items.filter((_, i) => i !== index)
}

/**
 * The current index after moving `from` → `to`: tracks the same playing item,
 * not the same position.
 */
export function trackedIndex(current: number, from: number, to: number): number {
  if (current === from) return to
  if (from < current && to >= current) return current - 1
  if (from > current && to <= current) return current + 1
  return current
}

/** The current index after removing `removed`, clamped to the new length. */
export function indexAfterRemove(current: number, removed: number, lengthAfter: number): number {
  if (lengthAfter <= 0) return -1
  if (removed < current) return current - 1
  if (removed === current) return Math.min(current, lengthAfter - 1)
  return current
}
