import { describe, expect, it } from 'vitest'
import { isFinished, playbackProgress, recommendationLabel, signalLabel } from '../home'

describe('recommendationLabel', () => {
  it('uses the reason for a legacy numbered cluster', () => {
    expect(
      recommendationLabel({
        name: 'For You · Mix 2',
        reason: 'Metal & Rock. Built around Ado and STAYC, which you have been playing.',
      }),
    ).toEqual({
      title: 'Metal & Rock',
      subtitle: 'Built around Ado and STAYC, which you have been playing.',
    })
  })

  it('keeps an anchor name as the title', () => {
    expect(recommendationLabel({ name: 'For You · K-Pop', reason: 'Your K-Pop shelf.' })).toEqual({
      title: 'K-Pop',
      subtitle: 'Your K-Pop shelf.',
    })
    expect(recommendationLabel({ name: 'Fresh Finds', reason: '' })).toEqual({
      title: 'Fresh Finds',
      subtitle: '',
    })
  })

  it('falls back to the mix name when the reason is empty', () => {
    expect(recommendationLabel({ name: 'For You · Mix 1', reason: '' }).title).toBe('Mix 1')
  })
})

describe('signalLabel', () => {
  it('translates backend vocabulary', () => {
    expect(signalLabel('genre: folk')).toBe('Genre: folk')
    expect(signalLabel('sounds like genre: folk')).toBe('Sounds like: folk')
    expect(signalLabel('artist: The Cure')).toBe('Artist: The Cure')
    expect(signalLabel('anchored semantic prompt')).toBe('Semantic match')
    expect(signalLabel('semantic prompt')).toBe('Semantic match')
  })

  it('passes unknown signals through', () => {
    expect(signalLabel('tempo: 120')).toBe('tempo: 120')
  })
})

describe('playbackProgress', () => {
  it('clamps and tolerates missing data', () => {
    expect(playbackProgress({ playedMs: 30000, durationMs: 60000 })).toBe(0.5)
    expect(playbackProgress({ playedMs: 90000, durationMs: 60000 })).toBe(1)
    expect(playbackProgress({ playedMs: 30000, durationMs: 0 })).toBe(0)
  })
})

describe('isFinished', () => {
  it('treats 95% as finished', () => {
    expect(isFinished({ completion: 0.96 })).toBe(true)
    expect(isFinished({ completion: 0.5 })).toBe(false)
  })
})
