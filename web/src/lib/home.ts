import type { PlaybackEvent, Recommendation } from './api'

/** Badge label for a recommendation kind. */
export const KIND_LABELS: Record<string, string> = {
  fresh: 'Fresh',
  rediscover: 'Rediscover',
  repeat: 'On repeat',
  genre: 'Genre',
  preset: 'Semantic',
  cluster: 'Cluster',
}

/**
 * The card label for a recommendation.
 *
 * Clusters are named after an anchor (artist/genre/tempo) and the name is
 * frozen per slot so name-keyed clients do not import a duplicate (ADR-057).
 * Rows created before that scheme are still "For You · Mix N"; for those the
 * first sentence of the reason carries the descriptor.
 */
export function recommendationLabel(rec: Pick<Recommendation, 'name' | 'reason'>): {
  title: string
  subtitle: string
} {
  const name = rec.name.replace(/^For You · /, '')
  if (/^Mix \d+$/.test(name)) {
    const [first, ...rest] = (rec.reason ?? '').split('. ')
    if (first) return { title: first, subtitle: rest.join('. ') }
  }
  return { title: name, subtitle: rec.reason ?? '' }
}

/** Turn a backend signal ("genre: folk", "artist: Ado") into plain language. */
export function signalLabel(raw: string): string {
  if (raw.startsWith('sounds like genre: ')) return `Sounds like: ${raw.slice('sounds like genre: '.length)}`
  if (raw.startsWith('genre: ')) return `Genre: ${raw.slice('genre: '.length)}`
  if (raw.startsWith('artist: ')) return `Artist: ${raw.slice('artist: '.length)}`
  if (raw.includes('semantic')) return 'Semantic match'
  return raw
}

/** Listen progress in 0..1, tolerant of missing durations. */
export function playbackProgress(event: Pick<PlaybackEvent, 'playedMs' | 'durationMs'>): number {
  if (!event.durationMs || event.durationMs <= 0) return 0
  return Math.min(1, Math.max(0, event.playedMs / event.durationMs))
}

/** A listen is "finished" once nearly all of it played. */
export function isFinished(event: Pick<PlaybackEvent, 'completion'>): boolean {
  return event.completion >= 0.95
}
