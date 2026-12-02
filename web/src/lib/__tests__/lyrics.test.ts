import { describe, expect, it } from 'vitest'
import { activeLineIndex, formatOffset, seekSecondsForLine } from '../lyrics'

const lines = [
  { start: 0, value: 'zero' },
  { start: 1000, value: 'one' },
  { start: 2500, value: 'two' },
]

describe('activeLineIndex', () => {
  it('tracks position including a 0 ms first line', () => {
    expect(activeLineIndex(lines, 0)).toBe(0)
    expect(activeLineIndex(lines, 999)).toBe(0)
    expect(activeLineIndex(lines, 1000)).toBe(1)
    expect(activeLineIndex(lines, 2600)).toBe(2)
  })

  it('returns -1 before the first line', () => {
    expect(activeLineIndex([{ start: 500, value: 'x' }], 100)).toBe(-1)
    expect(activeLineIndex([], 1000)).toBe(-1)
  })

  it('applies a positive nudge by looking ahead', () => {
    expect(activeLineIndex(lines, 600, 500)).toBe(1)
    expect(activeLineIndex(lines, 600, -500)).toBe(0)
  })
})

describe('seekSecondsForLine', () => {
  it('compensates the nudge and clamps at zero', () => {
    expect(seekSecondsForLine({ start: 2500, value: 'x' })).toBe(2.5)
    expect(seekSecondsForLine({ start: 1000, value: 'x' }, 500)).toBe(0.5)
    expect(seekSecondsForLine({ start: 0, value: 'x' }, 500)).toBe(0)
  })
})

describe('formatOffset', () => {
  it('formats the chip', () => {
    expect(formatOffset(0)).toBe('0.0s')
    expect(formatOffset(500)).toBe('+0.5s')
    expect(formatOffset(-500)).toBe('-0.5s')
  })
})
