import { describe, expect, it } from 'vitest'
import { indexAfterRemove, moveItem, nextIndex, removeItem, trackedIndex } from '../queue'

describe('nextIndex', () => {
  it('advances and wraps', () => {
    expect(nextIndex(0, 3, { shuffle: false, repeat: 'off', fromEnded: false })).toBe(1)
    expect(nextIndex(2, 3, { shuffle: false, repeat: 'off', fromEnded: false })).toBe(0)
  })

  it('stops at the end when the track ended and repeat is off', () => {
    expect(nextIndex(2, 3, { shuffle: false, repeat: 'off', fromEnded: true })).toBe(-1)
  })

  it('wraps when repeat is all', () => {
    expect(nextIndex(2, 3, { shuffle: false, repeat: 'all', fromEnded: true })).toBe(0)
  })

  it('returns -1 for an empty queue', () => {
    expect(nextIndex(0, 0, { shuffle: false, repeat: 'all', fromEnded: true })).toBe(-1)
  })

  it('shuffle never repeats the current index', () => {
    // First candidate equals the current index, the second does not.
    let calls = 0
    const random = () => (calls++ === 0 ? 0.5 : 0.7)
    expect(nextIndex(2, 5, { shuffle: true, repeat: 'all', fromEnded: false, random })).toBe(3)
  })

  it('falls back to the next track when the RNG is degenerate', () => {
    expect(nextIndex(2, 5, { shuffle: true, repeat: 'all', fromEnded: false, random: () => 0.4 })).toBe(3)
  })
})

describe('moveItem', () => {
  it('moves forward and backward', () => {
    expect(moveItem(['a', 'b', 'c', 'd'], 0, 2)).toEqual(['b', 'c', 'a', 'd'])
    expect(moveItem(['a', 'b', 'c', 'd'], 3, 1)).toEqual(['a', 'd', 'b', 'c'])
  })

  it('ignores out-of-range moves and does not mutate', () => {
    const items = ['a', 'b']
    expect(moveItem(items, 0, 5)).toEqual(items)
    expect(moveItem(items, -1, 0)).toEqual(items)
    expect(items).toEqual(['a', 'b'])
  })
})

describe('removeItem', () => {
  it('removes and copies', () => {
    const items = ['a', 'b', 'c']
    expect(removeItem(items, 1)).toEqual(['a', 'c'])
    expect(items).toEqual(['a', 'b', 'c'])
  })
})

describe('trackedIndex', () => {
  it('follows the playing item', () => {
    expect(trackedIndex(1, 1, 3)).toBe(3)
    expect(trackedIndex(2, 0, 3)).toBe(1)
    expect(trackedIndex(1, 3, 0)).toBe(2)
    expect(trackedIndex(2, 0, 1)).toBe(2)
  })
})

describe('indexAfterRemove', () => {
  it('keeps the current item when removing another', () => {
    expect(indexAfterRemove(2, 0, 3)).toBe(1)
    expect(indexAfterRemove(2, 3, 4)).toBe(2)
  })

  it('clamps when the current item is removed', () => {
    expect(indexAfterRemove(2, 2, 2)).toBe(1)
    expect(indexAfterRemove(0, 0, 0)).toBe(-1)
  })
})
