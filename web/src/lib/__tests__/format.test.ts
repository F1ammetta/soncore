import { describe, expect, it } from 'vitest'
import { fmtMs, fmtQuality, fmtTime, pct } from '../format'
import type { Track } from '../api'

describe('fmtTime', () => {
  it('formats minutes and hours', () => {
    expect(fmtTime(0)).toBe('0:00')
    expect(fmtTime(65)).toBe('1:05')
    expect(fmtTime(3661)).toBe('1:01:01')
  })

  it('clamps invalid values', () => {
    expect(fmtTime(-4)).toBe('0:00')
    expect(fmtTime(Number.NaN)).toBe('0:00')
  })
})

describe('fmtQuality', () => {
  const base = { format: 'flac', bitDepth: 16, sampleRate: 44100, bitrate: 900 } as Track
  it('shows hi-res bit depth', () => {
    expect(fmtQuality({ ...base, bitDepth: 24, sampleRate: 96000 })).toBe('FLAC · 24/96')
  })
  it('shows bitrate otherwise', () => {
    expect(fmtQuality(base)).toBe('FLAC · 900k')
    expect(fmtQuality(null)).toBe('')
  })
})

describe('pct', () => {
  it('clamps to 0..100', () => {
    expect(pct(-1)).toBe(0)
    expect(pct(0.5)).toBe(50)
    expect(pct(3)).toBe(100)
  })
})

describe('fmtMs', () => {
  it('converts milliseconds', () => {
    expect(fmtMs(200000)).toBe('3:20')
  })
})
