/**
 * API layer.
 *
 * Two surfaces:
 *  - `/api/*`   first-party session API (JSON in, JSON out).
 *  - `/rest/*`  OpenSubsonic, authenticated by the same session cookie. Used
 *    for everything the Subsonic surface already models well: browsing,
 *    search, playlists, star/rating, queue, lyrics, similar songs.
 *
 * Every request has a timeout and an abort path; GETs retry once on a network
 * blip. Errors are ApiError with the server's message where there is one.
 */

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

export type Artist = { id: string; name: string; albumCount: number; coverArt?: string }
export type Album = {
  id: string
  name: string
  artist?: string
  artistId?: string
  year?: number
  genre?: string
  songCount: number
  durationMs: number
  coverArt?: string
  playCount?: number
  created?: string
}

export type Playlist = {
  id: string
  name: string
  comment?: string
  owner?: string
  songCount: number
  durationMs: number
  coverArt?: string
  readonly?: boolean
  changed?: string
  entries: Track[]
}

export type LyricsLine = { start: number; value: string }
export type LyricsDoc = {
  found: boolean
  source?: string
  synced: boolean
  lang?: string
  offsetMs: number
  lines: LyricsLine[]
  plain?: string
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
  albumId?: string
  artistId?: string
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
  durationMs?: number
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

export type ScanStatus = {
  scanning: boolean
  count: number
  analysed?: number
  embedded?: number
  current?: string
  error?: string
  lastScan?: number
  startedAt?: number
  folderCount: number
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

export type SearchResults = {
  songs: Track[]
  albums: Album[]
  artists: Artist[]
}

export type ExplorePoint = {
  id: string
  x: number
  y: number
  title?: string
  artist?: string
  albumId?: string
  genre?: string
  key?: string
  energy?: number
  cluster: number
}

export type ExploreAxis = {
  label?: string
  correlation?: number
}

export type ExploreCluster = {
  id: number
  label: string
  size: number
}

export type ExploreResult = {
  space: 'embedding' | 'acoustic'
  points: ExplorePoint[]
  total: number
  plotted: number
  generatedAt: number
  cached: boolean
  explained: { x: number; y: number }
  axes: { x: ExploreAxis; y: ExploreAxis }
  clusters: ExploreCluster[]
}

export type AnalysisFeatures = {
  bpm?: number
  bpmConfidence?: number
  key?: string
  keyIndex?: number
  keyIsMinor?: boolean
  keyConfidence?: number
  lufs?: number
  dynamicRange?: number
  energy?: number
  brightness?: number
  acousticness?: number
  vocalPresence?: number
  spectralCentroid?: number
  spectralRolloff?: number
  zcr?: number
  peak?: number
  bandShares?: number[]
  analyzer?: string
  analyzedAt?: number
}

export type AnalysisResponse = {
  track: Track
  features?: AnalysisFeatures
  components?: { name: string; value: number }[]
  space?: string
  neighbours?: { track: Track; similarity: number }[]
}

export class ApiError extends Error {
  constructor(
    readonly status: number,
    message: string,
    readonly code?: number,
  ) {
    super(message)
  }
}

const unauthorisedEvent = 'soncore:unauthorized'

export const onUnauthorised = (fn: () => void) => {
  window.addEventListener(unauthorisedEvent, fn)
  return () => window.removeEventListener(unauthorisedEvent, fn)
}

type RequestOptions = {
  /** Milliseconds before the request is aborted. 0 disables the timeout. */
  timeoutMs?: number
  /** Extra attempts for idempotent requests on network failure. */
  retry?: number
  /** Do not dispatch the global sign-out event on a 401 (login). */
  quiet401?: boolean
}

async function request<T>(path: string, init: RequestInit = {}, opts: RequestOptions = {}): Promise<T> {
  const { timeoutMs = 20000, retry = 0, quiet401 = false } = opts
  const headers = new Headers(init.headers)
  if (init.body && !headers.has('Content-Type')) headers.set('Content-Type', 'application/json')

  for (let attempt = 0; ; attempt++) {
    const controller = new AbortController()
    const timer = timeoutMs > 0 ? setTimeout(() => controller.abort(), timeoutMs) : null
    try {
      const res = await fetch(path, {
        credentials: 'include',
        ...init,
        headers,
        signal: init.signal ?? controller.signal,
      })

      if (res.status === 401) {
        // Read the body first: the login route explains *why* (bad password),
        // and that message is the one the user needs.
        let message = 'not signed in'
        try {
          const body = (await res.json()) as { error?: string }
          if (body.error) message = body.error
        } catch {
          /* keep the default */
        }
        if (!quiet401) window.dispatchEvent(new CustomEvent(unauthorisedEvent))
        throw new ApiError(401, message)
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
    } catch (err) {
      const aborted = err instanceof DOMException && err.name === 'AbortError'
      if (aborted) throw new ApiError(0, 'The server took too long to answer')
      const retryable = err instanceof TypeError || (err instanceof ApiError && err.status >= 500)
      if (retryable && attempt < retry) continue
      throw err
    } finally {
      if (timer) clearTimeout(timer)
    }
  }
}

// --------------------------------------------------------------- OpenSubsonic

type RestValue = string | number | boolean | undefined | null | Array<string | number>
type RestParams = Record<string, RestValue>

type Song = {
  id: string
  parent?: string
  album?: string
  albumId?: string
  artist?: string
  artistId?: string
  title: string
  track?: number
  discNumber?: number
  year?: number
  genre?: string
  coverArt?: string
  size?: number
  duration?: number
  bitRate?: number
  samplingRate?: number
  channelCount?: number
  bitDepth?: number
  suffix?: string
  path?: string
  playCount?: number
  userRating?: number
  starred?: string
  created?: string
}

type SongAlbum = {
  id: string
  name: string
  song?: Song[]
  artist?: string
  artistId?: string
  coverArt?: string
  songCount?: number
  duration?: number
  year?: number
  genre?: string
  playCount?: number
  created?: string
}

type SongArtist = {
  id: string
  name: string
  albumCount?: number
  coverArt?: string
  album?: SongAlbum[]
}

type PlaylistEntry = {
  id: string
  name: string
  comment?: string
  owner?: string
  songCount?: number
  duration?: number
  coverArt?: string
  readonly?: boolean
  changed?: string
  entry?: Song[]
}

function secondsToMs(v: number | undefined): number {
  return Math.max(0, Math.round((v ?? 0) * 1000))
}

function isoToUnix(v: string | undefined): number | undefined {
  if (!v) return undefined
  const t = Date.parse(v)
  return Number.isFinite(t) ? Math.floor(t / 1000) : undefined
}

/** Convert a Subsonic song into the UI's track shape. */
export function trackFromSong(s: Song): Track {
  return {
    id: s.id,
    albumId: s.albumId ?? s.parent,
    album: s.album,
    artistId: s.artistId,
    artist: s.artist,
    title: s.title,
    trackNumber: s.track ?? 0,
    discNumber: s.discNumber ?? 1,
    year: s.year,
    genre: s.genre,
    durationMs: secondsToMs(s.duration),
    bitrate: s.bitRate ?? 0,
    sampleRate: s.samplingRate ?? 0,
    channels: s.channelCount ?? 0,
    bitDepth: s.bitDepth,
    format: s.suffix,
    filePath: s.path ?? '',
    playCount: s.playCount ?? 0,
    rating: s.userRating ?? 0,
    starredAt: isoToUnix(s.starred),
    createdAt: isoToUnix(s.created) ?? 0,
    analysed: false,
  }
}

export function albumFromAlbum(a: SongAlbum): Album {
  return {
    id: a.id,
    name: a.name,
    artist: a.artist,
    artistId: a.artistId,
    coverArt: a.coverArt ?? a.id,
    songCount: a.songCount ?? 0,
    durationMs: secondsToMs(a.duration),
    year: a.year,
    genre: a.genre,
    playCount: a.playCount ?? 0,
    created: a.created,
  }
}

export function artistFromArtist(a: SongArtist): Artist {
  return {
    id: a.id,
    name: a.name,
    albumCount: a.albumCount ?? 0,
    coverArt: a.coverArt ?? a.id,
  }
}

function playlistFromEntry(p: PlaylistEntry): Playlist {
  return {
    id: p.id,
    name: p.name,
    comment: p.comment,
    owner: p.owner,
    songCount: p.songCount ?? 0,
    durationMs: secondsToMs(p.duration),
    coverArt: p.coverArt ?? `pl-${p.id}`,
    readonly: p.readonly,
    changed: p.changed,
    entries: (p.entry ?? []).map(trackFromSong),
  }
}

/**
 * One OpenSubsonic call. Mutations go out as form POSTs, so no state changes
 * on a cacheable GET.
 */
async function rest<T = Record<string, unknown>>(
  method: string,
  params: RestParams = {},
  opts: { post?: boolean; timeoutMs?: number } = {},
): Promise<T> {
  const form = new URLSearchParams()
  for (const [key, value] of Object.entries(params)) {
    if (value === undefined || value === null) continue
    if (Array.isArray(value)) {
      for (const v of value) form.append(key, String(v))
    } else {
      form.set(key, String(value))
    }
  }
  form.set('f', 'json')

  // Every request needs a timeout and an abort path: a stalled getLyrics or
  // getPlaylist used to leave the UI promise pending forever. Streaming uses
  // <audio src>, never this helper, so a long-lived request is never expected.
  const controller = new AbortController()
  const timeoutMs = opts.timeoutMs ?? 20_000
  const timer = setTimeout(() => controller.abort(), timeoutMs)

  const once = async (): Promise<Response> => {
    if (opts.post) {
      return fetch(`/rest/${method}`, {
        method: 'POST',
        credentials: 'include',
        headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
        body: form.toString(),
        signal: controller.signal,
      })
    }
    return fetch(`/rest/${method}?${form.toString()}`, {
      credentials: 'include',
      signal: controller.signal,
    })
  }

  try {
    let res: Response
    try {
      res = await once()
    } catch (err) {
      // One retry for an idempotent GET (dropped connection, cold start).
      if (opts.post || controller.signal.aborted) throw err
      res = await once()
    }

    if (res.status === 401) {
      window.dispatchEvent(new CustomEvent(unauthorisedEvent))
      throw new ApiError(401, 'not signed in')
    }
    if (!res.ok) throw new ApiError(res.status, `request failed (${res.status})`)

    const body = (await res.json()) as { 'subsonic-response'?: Record<string, any> }
    const env = body['subsonic-response']
    if (!env) throw new ApiError(500, 'malformed response')
    if (env.status === 'failed') {
      const message = env.error?.message ?? 'request failed'
      throw new ApiError(res.status, message, env.error?.code)
    }
    return env as T
  } finally {
    clearTimeout(timer)
  }
}

// ------------------------------------------------------------------- the API

export const api = {
  login: (username: string, password: string) =>
    request<{ user: { id: string; username: string; admin: boolean } }>(
      '/api/login',
      { method: 'POST', body: JSON.stringify({ username, password }) },
      { quiet401: true },
    ),
  logout: () => request<{ ok: boolean }>('/api/logout', { method: 'POST', body: '{}' }),
  me: () => request<{ user: { id: string; username: string; admin: boolean } }>('/api/me'),

  // Library browsing, with sorting/filtering and a matching total.
  tracks: (
    opts: { limit?: number; offset?: number; q?: string; genre?: string; artistId?: string; albumId?: string; starred?: boolean; sort?: string } = {},
  ) => {
    const q = new URLSearchParams()
    if (opts.limit) q.set('limit', String(opts.limit))
    if (opts.offset) q.set('offset', String(opts.offset))
    if (opts.q) q.set('q', opts.q)
    if (opts.genre) q.set('genre', opts.genre)
    if (opts.artistId) q.set('artistId', opts.artistId)
    if (opts.albumId) q.set('albumId', opts.albumId)
    if (opts.starred) q.set('starred', 'true')
    if (opts.sort) q.set('sort', opts.sort)
    return request<{ tracks: Track[]; total: number }>(`/api/library/tracks?${q}`)
  },
  albums: () => request<{ albums: Album[] }>('/api/library/albums?limit=500'),
  artists: () => request<{ artists: Artist[] }>('/api/library/artists'),
  track: (id: string) => request<{ track: Track }>(`/api/tracks/${encodeURIComponent(id)}`),
  trackAnalysis: (id: string) =>
    request<AnalysisResponse>(`/api/tracks/${encodeURIComponent(id)}/analysis`),
  reanalyze: (id: string) =>
    request<{ ok: boolean }>(`/api/tracks/${encodeURIComponent(id)}/reanalyze`, {
      method: 'POST',
      body: '{}',
    }),
  lyrics: (trackId: string) =>
    request<LyricsDoc>(`/api/tracks/${encodeURIComponent(trackId)}/lyrics`),
  refreshLyrics: (trackId: string) =>
    request<LyricsDoc>(`/api/tracks/${encodeURIComponent(trackId)}/lyrics/refresh`, {
      method: 'POST',
      body: '{}',
    }),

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
    request<{ ok: boolean }>(`/api/mixes/${encodeURIComponent(id)}/publish`, { method: 'DELETE' }),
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

  explore: async (space?: 'embedding' | 'acoustic', refresh = false): Promise<ExploreResult> => {
    const q = new URLSearchParams()
    if (space) q.set('space', space)
    if (refresh) q.set('refresh', '1')
    const raw = await request<{
      space: 'embedding' | 'acoustic'
      total: number
      plotted: number
      generatedAt: number
      cached: boolean
      points: Array<{
        id: string
        x: number
        y: number
        t?: string
        a?: string
        al?: string
        g?: string
        k?: string
        e?: number
        c: number
      }>
      explained: { x: number; y: number }
      axes: { x: ExploreAxis; y: ExploreAxis }
      clusters: ExploreCluster[]
    }>(`/api/explore?${q}`, {}, { timeoutMs: 60000 })
    return {
      space: raw.space,
      total: raw.total,
      plotted: raw.plotted,
      generatedAt: raw.generatedAt,
      cached: raw.cached,
      explained: raw.explained ?? { x: 0, y: 0 },
      axes: raw.axes ?? { x: {}, y: {} },
      clusters: raw.clusters ?? [],
      points: raw.points.map((p) => ({
        id: p.id,
        x: p.x,
        y: p.y,
        title: p.t,
        artist: p.a,
        albumId: p.al,
        genre: p.g,
        key: p.k,
        energy: p.e,
        cluster: p.c ?? 0,
      })),
    }
  },

  exploreNeighbours: async (
    id: string,
    space: 'embedding' | 'acoustic',
    count = 24,
  ): Promise<string[]> => {
    const q = new URLSearchParams({ id, space, count: String(count) })
    const raw = await request<{ ids: string[] }>(`/api/explore/neighbours?${q}`)
    return raw.ids ?? []
  },

  stats: () => request<Stats>('/api/stats'),
  scan: () => request<ScanStatus>('/api/scan'),
  startScan: () => request<ScanStatus>('/api/scan', { method: 'POST', body: '{}' }),

  recommendations: (summary = false) =>
    request<{ recommendations: Recommendation[] }>(
      `/api/recommendations${summary ? '?summary=1' : ''}`,
    ),
  refreshRecommendations: () =>
    request<{ generated: number }>('/api/recommendations/refresh', {
      method: 'POST',
      body: '{}',
    }),
  history: (limit = 50) =>
    request<{ events: PlaybackEvent[]; limit: number }>(`/api/history?limit=${limit}`),

  scrobblers: () => request<{ lastfm: ScrobblerStatus }>('/api/scrobblers'),
  connectLastFM: () =>
    request<{ url: string }>('/api/scrobblers/lastfm/connect', { method: 'POST', body: '{}' }),
  completeLastFM: (token: string) =>
    request<{ username: string }>('/api/scrobblers/lastfm/complete', {
      method: 'POST',
      body: JSON.stringify({ token }),
    }),
  disconnectLastFM: () => request<void>('/api/scrobblers/lastfm', { method: 'DELETE' }),

  users: () => request<{ users: User[] }>('/api/users'),
  createUser: (input: { username: string; password: string; admin: boolean }) =>
    request<{ user: User }>('/api/users', { method: 'POST', body: JSON.stringify(input) }),
  updateUser: (id: string, input: Partial<Pick<User, 'admin' | 'enabled'>> & { password?: string }) =>
    request<{ user: User }>(`/api/users/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: JSON.stringify(input),
    }),
  deleteUser: (id: string) => request<void>(`/api/users/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  uploadPlaylistCover: async (id: string, file: File) => {
    const res = await fetch(`/api/playlists/${encodeURIComponent(id)}/cover`, {
      method: 'PUT',
      credentials: 'include',
      headers: { 'Content-Type': file.type || 'image/jpeg' },
      body: file,
    })
    if (!res.ok) {
      let message = 'could not upload the cover'
      try {
        const body = (await res.json()) as { error?: string }
        if (body.error) message = body.error
      } catch {
        /* ignore */
      }
      throw new ApiError(res.status, message)
    }
    return (await res.json()) as { coverArt: string; custom: boolean }
  },
  removePlaylistCover: (id: string) =>
    request<{ coverArt: string; custom: boolean }>(
      `/api/playlists/${encodeURIComponent(id)}/cover`,
      { method: 'DELETE' },
    ),
}

// ------------------------------------------------------- OpenSubsonic helpers

export const subsonic = {
  search: async (query: string, counts = { songs: 30, albums: 12, artists: 8 }): Promise<SearchResults> => {
    const res = await rest<{
      searchResult3?: { song?: Song[]; album?: SongAlbum[]; artist?: SongArtist[] }
    }>('search3', {
      query,
      songCount: counts.songs,
      albumCount: counts.albums,
      artistCount: counts.artists,
    })
    const r = res.searchResult3 ?? {}
    return {
      songs: (r.song ?? []).map(trackFromSong),
      albums: (r.album ?? []).map(albumFromAlbum),
      artists: (r.artist ?? []).map(artistFromArtist),
    }
  },

  album: async (id: string): Promise<{ album: Album & { songs: Track[] } }> => {
    const res = await rest<{ album?: SongAlbum }>('getAlbum', { id })
    const a = res.album ?? ({} as SongAlbum)
    return {
      album: {
        ...albumFromAlbum(a),
        songs: (a.song ?? []).map(trackFromSong),
      },
    }
  },

  artist: async (id: string): Promise<{ artist: Artist & { albums: Album[] } }> => {
    const res = await rest<{ artist?: SongArtist }>('getArtist', { id })
    const a = res.artist ?? ({} as SongArtist)
    return {
      artist: {
        ...artistFromArtist(a),
        albums: (a.album ?? []).map(albumFromAlbum),
      },
    }
  },

  topSongs: async (artist: string, count = 20): Promise<Track[]> => {
    const res = await rest<{ topSongs?: { song?: Song[] } }>('getTopSongs', { artist, count })
    return (res.topSongs?.song ?? []).map(trackFromSong)
  },

  similarSongs: async (id: string, count = 20): Promise<Track[]> => {
    const res = await rest<{ similarSongs2?: { song?: Song[] } }>('getSimilarSongs2', { id, count })
    return (res.similarSongs2?.song ?? []).map(trackFromSong)
  },

  song: async (id: string): Promise<Track> => {
    const res = await rest<{ song?: Song }>('getSong', { id })
    return trackFromSong(res.song ?? ({} as Song))
  },


  albumList: async (
    type: 'newest' | 'recent' | 'alphabeticalByName' | 'random' | 'starred' | 'frequent',
    size = 50,
    offset = 0,
  ): Promise<Album[]> => {
    const res = await rest<{ albumList2?: { album?: SongAlbum[] } }>('getAlbumList2', {
      type,
      size,
      offset,
    })
    return (res.albumList2?.album ?? []).map(albumFromAlbum)
  },

  genres: async (): Promise<{ name: string; songCount: number; albumCount: number }[]> => {
    const res = await rest<{ genres?: { genre?: { value: string; songCount: number; albumCount: number }[] } }>(
      'getGenres',
    )
    return (res.genres?.genre ?? []).map((g) => ({
      name: g.value,
      songCount: g.songCount,
      albumCount: g.albumCount,
    }))
  },

  starred: async (): Promise<SearchResults> => {
    const res = await rest<{
      starred2?: { song?: Song[]; album?: SongAlbum[]; artist?: SongArtist[] }
    }>('getStarred2')
    const r = res.starred2 ?? {}
    return {
      songs: (r.song ?? []).map(trackFromSong),
      albums: (r.album ?? []).map(albumFromAlbum),
      artists: (r.artist ?? []).map(artistFromArtist),
    }
  },

  playlists: async (): Promise<Playlist[]> => {
    const res = await rest<{ playlists?: { playlist?: PlaylistEntry[] } }>('getPlaylists')
    return (res.playlists?.playlist ?? []).map(playlistFromEntry)
  },

  playlist: async (id: string): Promise<Playlist> => {
    const res = await rest<{ playlist?: PlaylistEntry }>('getPlaylist', { id })
    return playlistFromEntry(res.playlist ?? ({} as PlaylistEntry))
  },

  createPlaylist: async (name: string, songIds: string[] = [], comment = '') => {
    const res = await rest<{ playlist?: PlaylistEntry }>(
      'createPlaylist',
      { name, songId: songIds, comment },
      { post: true },
    )
    return playlistFromEntry(res.playlist ?? ({} as PlaylistEntry))
  },

  updatePlaylist: async (
    id: string,
    change: { name?: string; comment?: string; add?: string[]; removeIndices?: number[] },
  ) =>
    rest('updatePlaylist', {
      playlistId: id,
      name: change.name,
      comment: change.comment,
      songIdToAdd: change.add,
      songIndexToRemove: change.removeIndices,
    }, { post: true }),

  deletePlaylist: (id: string) => rest('deletePlaylist', { id }, { post: true }),

  star: (id: string, on: boolean) => rest(on ? 'star' : 'unstar', { id }, { post: true }),
  rate: (id: string, rating: number) => rest('setRating', { id, rating }, { post: true }),

  scanStatus: async (): Promise<ScanStatus> => {
    const res = await rest<{
      scanStatus?: { scanning: boolean; count: number; currentScan?: string; error?: string; lastScan?: string; folderCount?: number }
    }>('getScanStatus')
    const s = res.scanStatus ?? { scanning: false, count: 0 }
    return {
      scanning: s.scanning,
      count: s.count,
      current: s.currentScan,
      error: s.error,
      lastScan: isoToUnix(s.lastScan),
      folderCount: s.folderCount ?? 1,
    }
  },

  startScan: () => rest('startScan', {}, { post: true }),

  ping: async (): Promise<{ version: string; serverVersion?: string; type?: string }> => {
    const res = await rest<{ version?: string; serverVersion?: string; type?: string }>('ping')
    return {
      version: res.version ?? '',
      serverVersion: res.serverVersion,
      type: res.type,
    }
  },

  saveQueue: (ids: string[], current?: string, positionMs = 0) =>
    rest(
      'savePlayQueue',
      { id: ids, current, position: Math.round(positionMs) },
      { post: true },
    ),

  getQueue: async (): Promise<{ ids: string[]; current?: string; positionMs: number; changed?: string }> => {
    const res = await rest<{
      playQueue?: { entry?: Song[]; current?: string; position?: number; changed?: string }
    }>('getPlayQueue')
    const q = res.playQueue ?? {}
    return {
      ids: (q.entry ?? []).map((s) => s.id),
      current: q.current,
      positionMs: q.position ?? 0,
      changed: q.changed,
    }
  },
}

/** Stream URL for an audio element (session cookie authenticates it). */
export function streamUrl(
  trackId: string,
  quality: 'direct' | 'opus160' | 'opus96' = 'direct',
  startSeconds = 0,
): string {
  const base = `/rest/stream?id=${encodeURIComponent(trackId)}`
  if (quality === 'direct') return base
  const bitrate = quality === 'opus160' ? 160 : 96
  const offset = Math.max(0, Math.floor(startSeconds))
  return `${base}&format=opus&maxBitRate=${bitrate}${offset > 0 ? `&offset=${offset}` : ''}`
}

export function coverUrl(id: string | undefined, size = 400): string | null {
  if (!id) return null
  return `/rest/getCoverArt?id=${encodeURIComponent(id)}&size=${size}`
}

export const PLAYBACK_STATES = ['starting', 'playing', 'paused', 'stopped'] as const
export type PlaybackState = (typeof PLAYBACK_STATES)[number]

/** reportPlayback carries the position, which is what makes history useful. */
export async function reportPlayback(
  trackId: string,
  positionMs: number,
  state: PlaybackState,
): Promise<void> {
  await rest(
    'reportPlayback',
    { mediaId: trackId, positionMs: Math.max(0, Math.round(positionMs)), state },
    { post: true },
  )
}

export async function scrobble(trackId: string, submission: boolean, timeSeconds?: number) {
  await rest(
    'scrobble',
    { id: trackId, submission: submission ? 'true' : 'false', time: timeSeconds },
    { post: true },
  )
}

/** Resolve arbitrary album/artist/track ids to a cover URL, preferring explicit art. */
export function albumCover(album: Album | undefined, size = 400): string | null {
  if (!album) return null
  return coverUrl(album.coverArt ?? album.id, size)
}
