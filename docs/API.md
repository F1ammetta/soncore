# API

Soncore speaks **OpenSubsonic 1.16.1**. Authentication supports Subsonic token
auth (`u`/`s`/`t`), legacy `p=` (HTTPS-only by default; `enc:<hex>` accepted),
API keys (`apiKey=`, `X-ND-Authorization`, `Authorization: Bearer`), HTTP Basic,
and Web UI session JWTs.

## OpenSubsonic (`/rest`)

* **System** — `ping`, `getLicense`, `tokenInfo`, `getUser`, `getUsers`,
  `getOpenSubsonicExtensions`, `getMusicFolders`, `getScanStatus`, `startScan`
* **Browsing** — `getIndexes`, `getMusicDirectory`, `getArtists`, `getArtist`,
  `getAlbum`, `getSong`, `getGenres`, `getAlbumList`, `getAlbumList2`,
  `search2`, `search3`
* **Media** — `stream`, `download`, `getCoverArt`, `getTranscodeDecision`,
  `getTranscodeStream`
* **Annotations / telemetry** — `star`, `unstar`, `setRating`, `scrobble`,
  `reportPlayback`, `getStarred`, `getStarred2`, `getRandomSongs`,
  `getSongsByGenre`, `getTopSongs`, `getNowPlaying`, `getPlayQueue`,
  `savePlayQueue`, `getPlayQueueByIndex`, `savePlayQueueByIndex`
* **Playlists** — `getPlaylists`, `getPlaylist`, `createPlaylist`,
  `updatePlaylist`, `deletePlaylist`
* **Similarity** — `getSimilarSongs`, `getSimilarSongs2`, plus the
  `sonicSimilarity` extension: `getSonicSimilarTracks`, `findSonicPath`
* **Lyrics** — `getLyrics`, `getLyricsBySongId`

Plus `GET /healthz`.

Generated playlists are materialised and return `coverArt`, `readonly` and
`validUntil`. Their id is stable per `(user, kind, key)` across regeneration.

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
| `POST /api/tracks/{id}/reanalyze` | Re-queue one track |
| `GET/POST /api/mixes`, `GET/PATCH/DELETE /api/mixes/{id}` | Smart mix CRUD |
| `POST/DELETE /api/mixes/{id}/publish` | Publish as a Subsonic playlist |
| `POST /api/mixes/{id}/refresh` | Regenerate a published playlist |
| `GET /api/history` | Recent plays with completion and skip |
| `GET /api/recommendations` | Generated playlists with tracks, reasons, covers |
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
