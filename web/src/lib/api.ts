export type Track = {
  id: string
  albumId?: string
  album?: string
  artistId?: string
  artist?: string
  title: string
  trackNumber: number
  discNumber: number
  year?: number
  genre?: string
  durationMs: number
  bitrate: number
  sampleRate: number
  channels: number
  bitDepth?: number
  format?: string
  filePath: string
  playCount: number
  rating: number
  starredAt?: number
  createdAt: number

  bpm?: number
  key?: string
  lufs?: number
  energy?: number
  brightness?: number
  acousticness?: number
  vocalPresence?: number
  analysed: boolean
}

export type MixStep = {
  track: Track
  relevance: number
  transition: number
  keyRelation?: string
  bpmDelta?: number
}

export type Mix = {
  id: string
  userId?: string
  name: string
  promptText?: string
  seedArtistIds: string[]
  includeArtistIds: string[]
  energyMin?: number
  energyMax?: number
  bpmMin?: number
  bpmMax?: number
  diversityFactor: number
  refreshIntervalMins: number
  updatedAt: number
}

export type Artist = { id: string; name: string; albumCount: number }
export type Album = {
  id: string
  name: string
  artist?: string
  year?: number
  songCount: number
  durationMs: number
  coverArt?: string
}

export type LyricsLine = { start?: number; value: string }
export type Lyrics = {
  displayArtist?: string
  displayTitle?: string
  synced: boolean
  lang?: string
  line?: LyricsLine[]
}

export type VibeResponse = {
  prompt: string
  seedArtistIds: string[]
  matchedArtists: { id: string; name: string }[]
  applied: string[]
  unmatched: boolean
  space: string
  diversity: number
  tracks: MixStep[]
}

export type PlaybackEvent = {
  trackId: string
  title: string
  artist: string
  album?: string
  startedAt: number
  playedMs: number
  durationMs: number
  completion: number
  skipped: boolean
}

export type Recommendation = {
  id: string
  kind: 'cluster' | 'rediscover' | 'fresh' | 'genre' | 'preset' | 'repeat'
  key: string
  name: string
  playlistId: string
  trackCount: number
  refreshIntervalMins: number
  generatedAt: number
  reason?: string
  coverArt?: string
  tracks: Track[]
}

export type User = {
  id: string
  username: string
  admin: boolean
  enabled: boolean
  createdAt: number
}

export type ScrobblerStatus = {
  configured: boolean
  connected: boolean
  username?: string
}

export type Stats = {
  library: {
    tracks: number
    albums: number
    artists: number
    genres: number
    analysed: number
    embedded: number
    playlists: number
  }
  playback: { events: number; positioned: number; skipRate: number; avgCompletion: number }
  topTracks: {
    trackId: string
    title: string
    artist: string
    plays: number
    avgCompletion: number
    skipRate: number
    avgPlayedMs: number
    trackDurationMs: number
  }[]
}

class ApiError extends Error {
  constructor(
    readonly status: number,
    message: string,
  ) {
    super(message)
  }
}

const unauthorisedEvent = 'soncore:unauthorized'

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers)
  if (init.body && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json')
  }
  const res = await fetch(path, { credentials: 'include', ...init, headers })

  if (res.status === 401) {
    window.dispatchEvent(new CustomEvent(unauthorisedEvent))
    throw new ApiError(401, 'not signed in')
  }
  if (!res.ok) {
    let message = `request failed (${res.status})`
    try {
      const body = (await res.json()) as { error?: string }
      if (body.error) message = body.error
    } catch {
      /* non-JSON error */
    }
    throw new ApiError(res.status, message)
  }
  if (res.status === 204) return undefined as T
  return (await res.json()) as T
}

export const onUnauthorised = (fn: () => void) => {
  window.addEventListener(unauthorisedEvent, fn)
  return () => window.removeEventListener(unauthorisedEvent, fn)
}

export const api = {
  login: (username: string, password: string) =>
    request<{ user: { id: string; username: string; admin: boolean } }>('/api/login', {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    }),
  logout: () => request<{ ok: boolean }>('/api/logout', { method: 'POST', body: '{}' }),
  me: () =>
    request<{ user: { id: string; username: string; admin: boolean } }>('/api/me'),

  tracks: (limit = 200, offset = 0) =>
    request<{ tracks: Track[]; total: number }>(
      `/api/library/tracks?limit=${limit}&offset=${offset}`,
    ),
  albums: () => request<{ albums: Album[] }>('/api/library/albums?limit=500'),
  artists: () => request<{ artists: Artist[] }>('/api/library/artists'),
  track: (id: string) => request<{ track: Track }>(`/api/tracks/${encodeURIComponent(id)}`),

  mixes: () => request<{ mixes: Mix[] }>('/api/mixes'),
  mix: (id: string, count = 20) =>
    request<{ mix: Mix; space: string; tracks: MixStep[]; playlistId: string }>(
      `/api/mixes/${encodeURIComponent(id)}?count=${count}`,
    ),
  createMix: (input: Partial<Mix> & { name: string }) =>
    request<{ mix: Mix }>('/api/mixes', { method: 'POST', body: JSON.stringify(input) }),
  updateMix: (id: string, input: Partial<Mix>) =>
    request<{ mix: Mix }>(`/api/mixes/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: JSON.stringify(input),
    }),
  deleteMix: (id: string) =>
    request<{ ok: boolean }>(`/api/mixes/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  publishMix: (id: string) =>
    request<{ playlistId: string; name: string; trackCount: number }>(
      `/api/mixes/${encodeURIComponent(id)}/publish`,
      { method: 'POST', body: '{}' },
    ),
  unpublishMix: (id: string) =>
    request<{ ok: boolean }>(`/api/mixes/${encodeURIComponent(id)}/publish`, {
      method: 'DELETE',
    }),
  refreshMix: (id: string) =>
    request<{ refreshed: boolean; trackCount: number }>(
      `/api/mixes/${encodeURIComponent(id)}/refresh`,
      { method: 'POST', body: '{}' },
    ),

  vibe: (prompt: string, count = 20) =>
    request<VibeResponse>('/api/vibe/query', {
      method: 'POST',
      body: JSON.stringify({ prompt, count }),
    }),

  stats: () => request<Stats>('/api/stats'),
  recommendations: () =>
    request<{ recommendations: Recommendation[] }>('/api/recommendations'),
  refreshRecommendations: () =>
    request<{ generated: number }>('/api/recommendations/refresh', {
      method: 'POST',
      body: '{}',
    }),
  history: (limit = 50) =>
    request<{ events: PlaybackEvent[]; limit: number }>(`/api/history?limit=${limit}`),

  scrobblers: () => request<{ lastfm: ScrobblerStatus }>('/api/scrobblers'),
  connectLastFM: () =>
    request<{ url: string }>('/api/scrobblers/lastfm/connect', {
      method: 'POST',
      body: '{}',
    }),
  completeLastFM: (token: string) =>
    request<{ username: string }>('/api/scrobblers/lastfm/complete', {
      method: 'POST',
      body: JSON.stringify({ token }),
    }),
  disconnectLastFM: () =>
    request<void>('/api/scrobblers/lastfm', { method: 'DELETE' }),

  users: () => request<{ users: User[] }>('/api/users'),
  createUser: (input: { username: string; password: string; admin: boolean }) =>
    request<{ user: User }>('/api/users', { method: 'POST', body: JSON.stringify(input) }),
  updateUser: (
    id: string,
    input: Partial<Pick<User, 'admin' | 'enabled'>> & { password?: string },
  ) =>
    request<{ user: User }>(`/api/users/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: JSON.stringify(input),
    }),
  deleteUser: (id: string) =>
    request<void>(`/api/users/${encodeURIComponent(id)}`, { method: 'DELETE' }),
}

/** Stream URL for an audio element (session cookie authenticates it). */
export function streamUrl(
  trackId: string,
  quality: 'direct' | 'opus160' | 'opus96' = 'direct',
): string {
  const base = `/rest/stream?id=${encodeURIComponent(trackId)}`
  if (quality === 'direct') return base
  const bitrate = quality === 'opus160' ? 160 : 96
  return `${base}&format=opus&maxBitRate=${bitrate}`
}

export function coverUrl(id: string | undefined, size = 400): string | null {
  if (!id) return null
  return `/rest/getCoverArt?id=${encodeURIComponent(id)}&size=${size}`
}

export async function lyrics(trackId: string): Promise<Lyrics | null> {
  try {
    const raw = await request<{ 'subsonic-response': { lyricsList?: { structuredLyrics?: Lyrics[] } } }>(
      `/rest/getLyricsBySongId?id=${encodeURIComponent(trackId)}&f=json`,
    )
    return raw['subsonic-response']?.lyricsList?.structuredLyrics?.[0] ?? null
  } catch {
    return null
  }
}

export async function star(trackId: string, on: boolean): Promise<void> {
  await request(`/rest/${on ? 'star' : 'unstar'}?id=${encodeURIComponent(trackId)}&f=json`)
}

export type PlaybackState = 'starting' | 'playing' | 'paused' | 'stopped'

/** reportPlayback carries the position, which is what makes history useful. */
export async function reportPlayback(
  trackId: string,
  positionMs: number,
  state: PlaybackState,
): Promise<void> {
  const pos = Math.max(0, Math.round(positionMs))
  await request(
    `/rest/reportPlayback?mediaId=${encodeURIComponent(trackId)}&positionMs=${pos}&state=${state}&f=json`,
  )
}

export async function scrobble(trackId: string, submission: boolean, timeMs?: number) {
  const t = timeMs ? `&time=${Math.floor(timeMs)}` : ''
  await request(
    `/rest/scrobble?id=${encodeURIComponent(trackId)}&submission=${submission}${t}&f=json`,
  )
}
