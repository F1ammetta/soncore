# API

Soncore speaks **OpenSubsonic 1.16.1**. Authentication supports Subsonic token
auth (`u`/`s`/`t`), legacy `p=` (HTTPS-only by default; `enc:<hex>` accepted),
API keys (`apiKey=`, `X-ND-Authorization`, `Authorization: Bearer`), HTTP Basic,
and Web UI session JWTs.

## OpenSubsonic (`/rest`)

Requests may be GET with parameters in the query string, or POST with
`Content-Type: application/x-www-form-urlencoded` (the `formPost` extension;
bodies are capped at 1 MiB). Both carry authentication and `f` the same way.

* **System** — `ping`, `getLicense`, `tokenInfo`, `getOpenSubsonicExtensions`,
  `getMusicFolders`, `getScanStatus`, `startScan`
* **User management** — `getUser`, `getUsers`, `createUser`, `updateUser`,
  `deleteUser`, `changePassword` (every mutation is admin-only except changing
  your own password; the last enabled admin cannot be removed or demoted)
* **Browsing** — `getIndexes`, `getMusicDirectory`, `getArtists`, `getArtist`,
  `getAlbum`, `getSong`, `getGenres`, `getAlbumList`, `getAlbumList2`,
  `getArtistInfo`, `getArtistInfo2`, `getAlbumInfo`, `getAlbumInfo2`,
  `search`, `search2`, `search3`

  The info methods return biographies, album notes and images from Last.fm
  when `SONCORE_LASTFM_API_KEY` is set (cached for a day, 4 s budget, and the
  wiki methods require a Pro-subscribed key). Similar artists are resolved to
  local library entries so clients can navigate them. Without a working key
  they still answer with a valid, empty payload — and the server logs the
  reason once instead of failing the request.
* **Media** — `stream`, `download`, `getCoverArt`, `getAvatar`,
  `getTranscodeDecision`, `getTranscodeStream`
* **Annotations / telemetry** — `star`, `unstar`, `setRating`, `scrobble`,
  `reportPlayback`, `getStarred`, `getStarred2`, `getRandomSongs`,
  `getSongsByGenre`, `getTopSongs`, `getNowPlaying`
* **Resume and queues** — `getBookmarks`, `createBookmark`, `deleteBookmark`,
  `getPlayQueue`, `savePlayQueue`, `getPlayQueueByIndex`,
  `savePlayQueueByIndex`
* **Playlists** — `getPlaylists`, `getPlaylist`, `createPlaylist`,
  `updatePlaylist`, `deletePlaylist`
* **Internet radio** — `getInternetRadioStations`,
  `createInternetRadioStation`, `updateInternetRadioStation`,
  `deleteInternetRadioStation` (per account, stored in SQLite)
* **Similarity** — `getSimilarSongs`, `getSimilarSongs2`, plus the
  `sonicSimilarity` extension: `getSonicSimilarTracks`, `findSonicPath`
* **Lyrics** — `getLyrics`, `getLyricsBySongId`
* **Chat** — `getChatMessages`, `addChatMessage`

Present because clients probe them, with these semantics:

| Method | Soncore |
|---|---|
| `jukeboxControl` | `action=status`/`get` returns an idle `jukeboxStatus`; queue actions are refused (Soncore streams to the client) |
| `getShares` | always empty; `createShare`/`updateShare`/`deleteShare` report "not supported" |
| `getPodcasts`, `getNewestPodcasts` | empty; the podcast mutations and `getPodcastEpisode` report "not supported" |
| `getVideos`, `getVideoInfo`, `getCaptions`, `hls` | nothing to serve; Soncore indexes audio (`getVideos` returns an empty list, the rest report "not supported") |
| `getAvatar` | the embedded application icon; accounts have no per-user image |

Every listed method answers with a Subsonic envelope. An unknown method returns
error code 70 and is logged with the calling client, so holes in the surface are
visible instead of silent.

Plus `GET /healthz`.

Generated playlists are materialised and return `coverArt`, `readonly` and
`validUntil`. Their id is stable per `(user, kind, key)` across regeneration.

Ids are opaque strings of one kind letter plus 32 hex characters
(`t…` track, `a…` album, `r…` artist, `p…` playlist, `m…` mix): they are
deterministic, contain no hyphens and never start with a digit, so Linux
clients can embed them in D-Bus object paths (Feishin's MPRIS bridge does).
See ADR-053.

## Web UI API (`/api/*`)

The first-party UI uses the session cookie (the JWT from `POST /api/login`), not
Subsonic token auth:

| Endpoint | Purpose |
|---|---|
| `POST /api/login`, `/api/logout`, `GET /api/me` | Session |
| `GET /api/library/tracks` | Paged tracks with acoustic telemetry |
| `GET /api/library/albums`, `/api/library/artists` | Browsing |
| `GET /api/tracks/{id}` | One track + telemetry |
| `GET /api/tracks/{id}/analysis` | Raw features, named components, neighbours |
| `GET/POST /api/tracks/{id}/lyrics` | Lyrics document with source, synced flag, offset and lines; POST is `…/lyrics/refresh` and drops the cache first |
| `POST /api/tracks/{id}/reanalyze` | Re-queue one track |
| `GET/POST /api/mixes`, `GET/PATCH/DELETE /api/mixes/{id}` | Smart mix CRUD |
| `PUT/DELETE /api/playlists/{id}/cover` | Custom playlist cover (raw `image/*` body, owner or admin); without one a playlist shows the composed collage |
| `POST/DELETE /api/mixes/{id}/publish` | Publish as a Subsonic playlist |
| `POST /api/mixes/{id}/refresh` | Regenerate a published playlist |
| `GET /api/history` | Recent plays with completion and skip |
| `GET /api/recommendations` | Generated playlists with tracks, reasons, covers |
| `GET /api/explore` | 2D acoustic map (`?space=embedding|acoustic`, `?refresh=1`); cached for 15 minutes |
| `POST /api/recommendations/refresh` | Regenerate now |
| `POST /api/vibe/query` | Hybrid prompt retrieval → ordered preview |
| `GET /api/stats` | Library, analysis and listening telemetry |
| `GET/POST /api/users`, `PATCH/DELETE /api/users/{id}` | Admin account management |
| `GET /api/scrobblers`, `POST /api/scrobblers/lastfm/connect`, `DELETE /api/scrobblers/lastfm` | Scrobbling status/linking |
| `GET /api/scrobblers/lastfm/callback` | Last.fm redirect target |

Mutating requests must send `Content-Type: application/json` (cross-site forms
cannot do that without a CORS preflight, which is never granted). The session
cookie is `HttpOnly` and `SameSite=Strict`.

`GET /` serves the embedded SPA; unknown non-API paths fall back to
`index.html`. `/rest/*` accepts the session cookie when no Subsonic credentials
are supplied, so `<audio>` and cover requests work from the UI (ADR-036).
