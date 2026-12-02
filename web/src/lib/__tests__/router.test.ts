import { describe, expect, it } from 'vitest'
import { match } from '../router.svelte'

describe('match', () => {
  it('extracts parameters', () => {
    expect(match('/albums/:id', '/albums/a123')).toEqual({ id: 'a123' })
    expect(match('/mixes/:id', '/mixes/m1')).toEqual({ id: 'm1' })
  })

  it('rejects different shapes', () => {
    expect(match('/albums/:id', '/albums')).toBeNull()
    expect(match('/albums/:id', '/artists/x')).toBeNull()
    expect(match('/albums', '/albums/a/b')).toBeNull()
  })

  it('decodes parameter values', () => {
    expect(match('/albums/:id', '/albums/a%20b')).toEqual({ id: 'a b' })
  })
})
