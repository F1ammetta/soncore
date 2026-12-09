# Changelog

All notable changes to Soncore are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/). Because the project is pre-1.0,
minor releases may include behaviour or data-model changes; they are called out
in the release notes.

## [0.3.0] - 2026-12-08

Everything a listener sees is now derived from their own listening. The
recommendation shelf became a handful of clusters named after what is actually
in them, and a Last.fm export can seed a new account's history.

### Security

- `getPlaylist` returns a playlist only to the account that owns it. Another
  user's id (including another admin's) is reported as not found, so
  generated-playlist reasons and contents no longer leak across accounts.
- `getAlbumList2` `type=recent` and `type=frequent` now aggregate the caller's
  `playback_events` instead of reading the global `tracks.last_played_at` and
  `play_count` columns. On a shared install one person's plays appeared on
  everybody's "recently played" and "most played" shelves.
- `type=highest` orders by the caller's own ratings. The legacy global
  `tracks.rating` column stopped being written when ratings became per user
  (ADR-055), so the list had silently fallen back to alphabetical order.

### Added

- `soncore import lastfm --file EXPORT.csv --user NAME` seeds `playback_events`
  from a Last.fm export, so recommendations start from real history instead of
  an empty account. Only plays whose title *and* artist credit resolve to a
  library track are imported; a title-only match is rejected because a large
  export is full of songs the library does not have. The import is idempotent
  (hashed ids plus a 60-second same-track window, so Soncore's own scrobbles
  are not counted twice), reversible with `--undo`, and reportable with
  `--dry-run`.
- Artist credits joined with `•` are split like `;`, so
  `Nightcord at 25:00 • Kanade Yoisaki` matches a library tagged with either.

### Changed

- Recommendations are clusters only. Genre anchors and CLAP semantic presets
  were library-wide and produced identical `For You · Hip-Hop/K-Pop/Pop`
  shelves for every account, so they are no longer generated; the next refresh
  deletes the old `genre:*`/`preset:*` playlists. CLAP text remains in vibe
  search.
- The number of clusters follows the evidence (2–6 with the current heuristic)
  instead of always three.
- Clusters are named after an anchor — a dominant seed artist, a genre, a tag
  pair, or a tempo/energy label — instead of `For You · Mix 1..N`. The name is
  frozen per slot across refreshes so name-keyed clients do not import
  duplicates; existing `Mix N` rows are renamed once.
- A repeated tempo/energy name is qualified with the playlist's artist
  (`Uptempo · Ado`) rather than numbered (`Uptempo 3`).
- A cluster's reason describes the artists in that playlist, not one global
  seed set shared by every card.

### Performance

- The per-user album shelves replace a per-album correlated scan with a single
  aggregate over the listener's events (14 ms instead of 5.6 s for a
  9,000-play account).

### Docs

- ADR-056/057, BACKLOG B-16–B-18, architecture, README (history import),
  CLIENT-QUIRKS (renamed playlists) and site copy updated.

**Full Changelog**: https://github.com/F1ammetta/soncore/compare/v0.2.0...v0.3.0

## [0.2.0] - 2026-12-06

The post-audit security and robustness release. It changes the ownership model
for stars and ratings and ships migration **0015**; back up the database before
upgrading.

### Security and multi-user

- Playlist update/delete now enforce ownership in SQL; generated playlists are
  read-only for non-admins.
- Stars and ratings are per user in `user_annotations` (migration 0015). Legacy
  global stars/ratings are attributed to the first admin; other accounts start
  with an empty personal view. Browse, search, playlists, now-playing, sonic
  and `/api` responses overlay the caller's annotations, and `getTopSongs`
  ranks by the caller's playback events.
- Web login gets a per-IP/username rate limiter and a two-slot Argon2
  semaphore. Session JWTs carry `session_version`, bumped on password changes
  and account disablement, so old cookies are rejected immediately.
- `X-Forwarded-Proto` is trusted only with `SONCORE_TRUST_PROXY`;
  `/api/webui/me` rechecks the account.
- The database and WAL sidecars are forced to `0600`; the process sets umask
  `0077`.
- The scanner refuses destructive prunes when the music root yields no files or
  loses more than 80 % of the library, unless
  `SONCORE_ALLOW_MASS_DELETE=true`.
- Request list/count sizes are bounded; `/healthz?ready=1` checks SQLite
  readiness.
- NGINX access logs use `$uri`, so legacy query-string credentials are not
  recorded.

### Streaming and media

- `maxBitRate` now triggers same-format transcoding, and `transcodeDecision`
  shares one decision helper with `stream`/`download`.
- Transcoder work is bounded: at most two ffmpeg processes, one thread each,
  stderr capped at 32 KiB, and cover sizes snapped to an allowlist.
- Tracks store `album_artist_id`, so `albumArtists` is the release artist rather
  than the track performer.
- Artwork lookup skips `.noart`/temp files, checks known extensions directly,
  writes originals and resizes atomically under a per-key lock, and bounds
  concurrent resizes.
- Album-art ETags include the file stat and revalidate instead of being
  immutable; playlist cover uploads use per-upload temp files.

### Analysis and backfill

- Backfill runs after every scan and on a two-minute ticker, so jobs dropped by
  the lossy enqueue channel no longer wait for a restart.
- Trigger is single-flight; embedder and text-embedder teardown share the same
  mutex.
- Non-UTF-8 paths, zero-audio files and zero-duration results are recorded as
  unsupported skips instead of being retried forever.
- systemd gets `TimeoutStopSec=600` so an in-flight analysis is not SIGKILLed.
- Rust FFI teardown and panic-boundary fixes.

### Recommendations and the map

- Recommendations keep existing playlists when generation is empty and fall
  back to 22-d acoustic vectors when CLAP embeddings are unavailable.
- Clustering uses a deterministic sample; `rankBySimilarity` precomputes scores;
  MMR precomputes its penalty; `generateMix` uses one vector space and a
  candidate bound.
- `/api/explore` answers cache hits before loading vectors, loads only the
  selected space, serialises cache-miss projections, and honours cancellation.
- Partial mix `PATCH` preserves filters unless `clearFilters` is set.

### Web UI

- REST calls have a 20-second `AbortController` timeout and retry idempotent
  GETs once instead of leaving the UI pending forever.
- Transcode seeks carry a server-side offset; quality switches resume at the
  current position; `Infinity` durations fall back to track metadata.
- Repeat-one clears `finishedToken` and reports the new listen; direct play
  sends the start ping explicitly while a transcode reload already did.
- Last.fm: the auth URL now carries a `cb` callback built from
  `SONCORE_PUBLIC_URL` or the request/proxy headers, the Connections page
  redirects in the same tab, and the URL/token paste field is a secondary
  disclosure. The callback completes the link and returns to
  `/connections?lastfm=connected`.
- The scanner now defaults to a **1-minute quick scan**
  (`SONCORE_SCAN_INTERVAL=1m`), matching Navidrome. The pass is incremental;
  `0` disables the timer.

### CI and docs

- CI runs `go test -race`, a linked `-tags soncore_dsp` job, and
  `cargo test --features embed`.
- Added the `develop` integration branch model, a client-quirks page, and
  backlog items B-13/B-14/B-15 for bounded vector retrieval, per-listen
  scrobble keys, and per-user play counters.

### Migration notes

- Migration **0015** adds `user_annotations`, `users.session_version`,
  `playback_events.last_report_at` and `tracks.album_artist_id`, plus a
  playlist-items index. Back up the SQLite database first.
- Existing global stars/ratings are copied to the first admin account. Other
  users start with no stars/ratings; their future annotations are personal.

**Full Changelog**: https://github.com/F1ammetta/soncore/compare/v0.1.7...v0.2.0

## Earlier releases

See the [GitHub releases](https://github.com/F1ammetta/soncore/releases) for
0.1.0 through 0.1.7.
