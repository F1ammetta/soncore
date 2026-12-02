# Soncore

[![CI](https://github.com/F1ammetta/soncore/actions/workflows/ci.yml/badge.svg)](https://github.com/F1ammetta/soncore/actions/workflows/ci.yml)
[![License: AGPL-3.0](https://img.shields.io/badge/license-AGPL--3.0-blue.svg)](LICENSE)

A single-binary, self-hosted **OpenSubsonic** music server built to surpass
Navidrome on discovery: acoustic similarity, harmonic vibe mixing, synced
lyrics, and listening-behaviour-aware radio — while staying 100% compatible
with native clients such as **Symfonium**.

```
Symfonium / any Subsonic client
            │  HTTPS
        ┌───▼────┐
        │ NGINX  │  TLS, proxy_buffering off
        └───┬────┘
            │ 127.0.0.1:4533
    ┌───────▼─────────────────────────┐
    │ Go control plane                │
    │ HTTP · auth · scanner · SQLite  │
    │ streaming · transcode orchestration │
    └───────┬─────────────────────────┘
            │ cgo, synchronous C ABI
    ┌───────▼─────────────────────────┐
    │ Rust compute plane              │
    │ symphonia · rustfft · ebur128   │
    │ BPM · key · LUFS · timbre       │
    │ (M3: CLAP/MERT embeddings)      │
    └─────────────────────────────────┘
```

* **Go** owns all concurrency, HTTP, SQLite, scanning, and process
  orchestration.
* **Rust** is a library of synchronous, single-threaded-per-call compute
  kernels behind a tiny C ABI. No `tokio`, no async Rust, no callbacks.
* **SQLite** in WAL mode is the single source of truth. `sqlite-vec` virtual
  tables join it in Milestone 3.

## Status

| Milestone | Scope | State |
|---|---|---|
| **M1** | Go control plane: config, schema, auth, scanner, streaming, OpenSubsonic API | **Complete and verified on real hardware** |
| **M2** | Rust DSP kernels via cgo (BPM, key, LUFS, timbre) + lyrics waterfall | **Complete and verified on real hardware** |
| **M3** | ONNX Runtime, CLAP embeddings, `sqlite-vec`, similarity endpoints | **Complete** — `sqlite-vec`, acoustic vectors, CLAP embeddings and all four similarity endpoints verified. MERT deferred (see BACKLOG B-7) |
| **M4** | Vibe engine and Web UI | **MVP complete** — mix engine, session API, and an embedded Svelte UI (vibe home, library, mixes, now playing with synced lyrics, stats). Acoustic map outstanding |

Detailed progress, verification numbers, and next steps live in
[docs/DEVELOPMENT.md](docs/DEVELOPMENT.md).

## Quick start

Requirements: Go 1.26+, a C toolchain (`cgo`), `ffmpeg`/`ffprobe`. Rust is
only needed for the M2 compute plane (`rustup`, stable).

```bash
make build

export SONCORE_MUSIC_DIR=/srv/music
export SONCORE_DATA_DIR=/var/lib/soncore
export SONCORE_ADMIN_USER=admin
export SONCORE_ADMIN_PASSWORD='change-me'

./bin/soncore
```

The server binds `127.0.0.1:4533` by default. On first start it:

1. creates the SQLite schema (embedded migrations),
2. creates the admin user with an Argon2id hash **and** an AES-256-GCM-sealed
   copy for Subsonic token auth,
3. generates `data/secret.key` (mode `0600`) if `SONCORE_SECRET_KEY` is unset,
4. starts scanning the library.

Verify with a Subsonic token request:

```bash
SALT=abcdef
TOKEN=$(printf 'change-me%s' "$SALT" | md5sum | cut -d' ' -f1)

curl -s "http://127.0.0.1:4533/rest/ping?u=admin&s=$SALT&t=$TOKEN&f=json"
curl -s "http://127.0.0.1:4533/rest/getArtists?u=admin&s=$SALT&t=$TOKEN&f=json"
curl -s "http://127.0.0.1:4533/rest/search3?u=admin&s=$SALT&t=$TOKEN&f=json&query=&songCount=100"
```

## Configuration

Everything is environment-driven so the binary drops into a systemd unit
without a config file. See [deploy/soncore.env.example](deploy/soncore.env.example).

| Variable | Default | Purpose |
|---|---|---|
| `SONCORE_BIND_ADDR` | `127.0.0.1:4533` | Listen address (keep on loopback behind NGINX) |
| `SONCORE_MUSIC_DIR` | `/srv/music` | Library root |
| `SONCORE_DATA_DIR` | `./data` | SQLite DB, secret key, caches |
| `SONCORE_SECRET_KEY` | auto-generated | 32-byte key (hex/base64/raw) for AES-256-GCM |
| `SONCORE_TRUST_PROXY` | `false` | Honour `X-Forwarded-*` / `X-Real-IP` |
| `SONCORE_DEFAULT_FORMAT` | `json` | Response format when `f` is absent (`json`/`xml`) |
| `SONCORE_SCAN_ON_START` | `true` | Initial library scan |
| `SONCORE_SCAN_INTERVAL` | `6h` | Periodic rescan (`0` disables) |
| `SONCORE_SCAN_WORKERS` | `NumCPU/2` | Metadata parse concurrency |
| `SONCORE_ANALYZE_ON_START` | `true` | Backfill analysis for unanalyzed tracks at boot |
| `SONCORE_ANALYZE_WORKERS` | `1` | DSP worker pool size (keep small on low-power boxes) |
| `SONCORE_LYRICS_PROVIDERS` | `lrclib,netease,qq` | External lyrics waterfall, in order; `none` = local only |
| `SONCORE_LYRICS_TIMEOUT` | `8s` | Per-provider request budget |
| `SONCORE_LYRICS_NEGATIVE_TTL` | `336h` | How long a "no lyrics" result is cached |
| `SONCORE_EMBED_MODEL` | *(unset)* | Path to a CLAP audio-tower ONNX file; enables embeddings (needs `make build-embed`) |
| `SONCORE_EMBED_TEXT_MODEL` | *(unset)* | Path to the CLAP text tower (semantic prompt search) |
| `SONCORE_EMBED_TOKENIZER` | *(unset)* | HuggingFace `tokenizer.json` for the text tower |
| `SONCORE_FFMPEG` / `SONCORE_FFPROBE` | `ffmpeg` / `ffprobe` | Tool paths |
| `SONCORE_ADMIN_USER` | `admin` | Bootstrap username |
| `SONCORE_ADMIN_PASSWORD` | generated | Bootstrap password (logged once if generated) |
| `SONCORE_ALLOW_INSECURE_LEGACY` | `false` | Allow plaintext `p=` over HTTP (debug only) |
| `SONCORE_ONLINE_ART` | `true` | Fetch missing album art from Deezer/iTunes (keyless) |
| `SONCORE_LASTFM_API_KEY` / `SONCORE_LASTFM_SECRET` | — | Enable Last.fm scrobbling. New Last.fm API accounts require Pro; an existing key keeps working. The callback URL belongs to the API account, so if it points elsewhere use the "paste token" fallback on Connections. |
| `SONCORE_LOG_LEVEL` | `info` | `debug` / `info` / `warn` / `error` |
| `SONCORE_SESSION_TTL` | `720h` | Web UI session lifetime |

## API surface

Soncore speaks OpenSubsonic **1.16.1**. Authentication supports Subsonic
token auth (`u`/`s`/`t`), legacy `p=` (HTTPS-only by default), API keys
(`apiKey=`, `X-ND-Authorization`, `Authorization: Bearer`), HTTP Basic, and
Web UI JWTs.

Implemented methods:

* **System** — `ping`, `getLicense`, `tokenInfo`, `getOpenSubsonicExtensions`,
  `getMusicFolders`, `getScanStatus`, `startScan`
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
  `sonicSimilarity` extension: `getSonicSimilarTracks` and `findSonicPath`
* **Lyrics** — `getLyrics`, `getLyricsBySongId` via a waterfall: embedded tag →
  `.lrc` sidecar → LRCLIB → NetEase → QQ, with a 14-day negative cache

Plus `GET /healthz`.

## Web UI API

The first-party UI talks to `/api/*` with its session cookie (the same JWT
issued by `POST /api/login`), not Subsonic token auth:

| Endpoint | Purpose |
|---|---|
| `POST /api/login`, `/api/logout`, `GET /api/me` | Session |
| `GET /api/library/tracks` | Paged tracks **with acoustic telemetry** (BPM, Camelot key, LUFS, energy…) |
| `GET /api/library/albums`, `/api/library/artists` | Browsing |
| `GET /api/tracks/{id}` | One track + telemetry |
| `GET /api/tracks/{id}/analysis` | Raw features, named 22-d components, nearest neighbours |
| `POST /api/tracks/{id}/reanalyze` | Re-queue one track (DSP debugging) |
| `GET/POST /api/mixes`, `GET/PATCH/DELETE /api/mixes/{id}` | Smart mix CRUD; `GET` regenerates the track list |
| `POST/DELETE /api/mixes/{id}/publish` | Publish the mix as a real Subsonic playlist (Symfonium) / remove it |
| `POST /api/mixes/{id}/refresh` | Regenerate a published playlist now |
| `GET /api/history` | Recent plays with completion ratio and skip flag |
| `GET /api/recommendations` | Generated playlists (clusters, rediscover, fresh, genre anchors, semantic presets) with their tracks |
| `POST /api/recommendations/refresh` | Regenerate them now |
| `POST /api/vibe/query` | Hybrid prompt retrieval (metadata + clusters + CLAP text) → ordered preview |
| `GET /api/stats` | Library, analysis and listening telemetry |
| `GET/POST /api/users`, `PATCH/DELETE /api/users/{id}` | Admin: list, create, update (flags, password) and delete accounts |
| `GET /api/scrobblers`, `POST /api/scrobblers/lastfm/connect`, `DELETE /api/scrobblers/lastfm` | External scrobbling status/linking |
| `GET /api/scrobblers/lastfm/callback` | Last.fm redirect target (token-authenticated) |

Mutating requests must send `Content-Type: application/json` (a cross-site form
post cannot do that without a CORS preflight, which this server never grants).
The session cookie is `HttpOnly` and `SameSite=Strict`.

`GET /` serves the embedded SPA (built by `make web`), and unknown non-API
paths fall back to `index.html`. Without a built UI the binary serves a
placeholder page. The bundle is ~38 kB of JS and ~6 kB of CSS gzipped.

`/rest/*` additionally accepts the session cookie when no Subsonic credentials
are supplied, so `<audio>` and cover-art requests work from the UI (ADR-036).

## Audio analysis

With the Rust compute plane linked (`make build-dsp`), every indexed track is
analyzed in the background:

| Feature | Method |
|---|---|
| Tempo | spectral-flux onset envelope → zero-padded tempogram (no octave folding) |
| Key | chroma vector + Krumhansl-Schmuckler, plus Camelot code |
| Loudness | EBU R128 integrated (LUFS) |
| Dynamic range | p95 − p10 frame RMS |
| Timbre | spectral centroid, 85% rolloff, zero-crossing rate, 8 octave-band shares |
| Mood proxies | energy, brightness, acousticness, vocal presence |

Analysis is bounded: mono, 11,025 Hz, 600 s cap, one or two workers. Results
live in `track_audio_features` and feed similarity and the future vibe engine.
Unsupported containers (e.g. Opus) are recorded as
`unsupported:<ext>` instead of being retried forever.

### Recommendations

With embeddings and a little listening history, Soncore generates playlists that
maintain themselves:

| Playlist | Basis |
|---|---|
| `For You · <name>` ×3 | k-means over the neighbourhood of the tracks you have played; ordered by harmonic/tempo transitions |
| `Rediscover` | finished (or repeatedly played) but not heard in 30 days |
| `Fresh Finds` | never played, nearest to what you actually finish |
| `For You · <genre>` ×≤2 | a real tag with ≥ 25 tracks (`K-Pop`, `Pop`) |
| `For You · <preset>` ×≤2 | CLAP text prompts (`Metal`, `Hip-Hop`, `Jazz`…) above a measured similarity floor |
| `On Repeat` | tracks you started ≥ 3 times in the last 30 days |

Every generated playlist has a composed cover (a 2×2 collage of its albums),
a one-line reason in its comment, `readonly` and a `validUntil` hint. At most
ten exist, so they do not bury manual ones. They are
real Subsonic playlists, so Symfonium sees them after a sync. Clusters, anchors
and presets regenerate daily; Fresh and Rediscover every six hours so a track
you just played leaves Fresh the same day. They also regenerate **early** once
you have played five new tracks (or ten plays) since the last generation, so a
fresh set is not stuck on yesterday's listening (`POST
/api/recommendations/refresh` forces all of them).
Clusters are built from **your plays**, not the library: k-means runs over the
tracks you listened to, and each region expands into the nearest music. A burst
of a new genre therefore claims its own playlist instead of being outvoted by a
bigger part of the library. Sessions you play back-to-back feed a personal
co-listening graph, and cluster playlists are shaped into an energy arc. Genre
anchors are ranked by what you play, and presets are ordered by closeness to
your taste.
Cluster names come from the tracks actually in the playlist — a genre when it
covers ≥ 25 %, else an artist, else two tags together (`Pop & K-Pop`), else a
tempo/energy label. A semantic preset is only created when the library really
contains that sound; otherwise it is skipped rather than faked. With no history
the playlists fall back to the library's own structure.

Scrobble-only clients still drive clusters and Fresh; completion and skip
detection need `reportPlayback` with a position, which the built-in player sends.

### Similarity

Two search spaces are indexed in-process by `sqlite-vec`:

| Space | Vector | When |
|---|---|---|
| **Embeddings** | 512-d CLAP audio tower | when a model is configured and the track is embedded |
| **Acoustic** | 22-d hand-crafted descriptors | always, as the fallback |

Endpoints prefer embeddings and degrade to acoustic vectors per track:

* `getSonicSimilarTracks` and `findSonicPath` (the OpenSubsonic
  `sonicSimilarity` extension) return `sonicMatch` entries with a normalised
  0..1 score.
* `getSimilarSongs2` / `getSimilarSongs` use the same ranking and fall back to
  album/artist neighbours for tracks that are not analyzed yet.
* Adding a descriptor bumps `db.AnalyzerVersion`, which invalidates old rows at
  boot so everything is recomputed rather than left half-filled.
* Swapping to a different embedding model drops embeddings from the old model
  automatically (they would otherwise mix incompatible spaces).

The CLAP path takes three 10-second windows per track (at 30 s, 75 s and 120 s),
runs the audio tower, L2-normalises each window, averages, and normalises again.
It costs roughly **1.2 s per track** on the N150 (~38 min for 1,931 tracks).

Measured separation, same library: a rock track scores **0.95** against another
track from the same album and **0.84** against an unrelated K-pop track. The
acoustic fallback is much coarser by design — see
[docs/DEVELOPMENT.md](docs/DEVELOPMENT.md).

## Build and test

```bash
make build          # pure Go binary (DSP stub; works without Rust)
make build-dsp      # Rust staticlib + Go with -tags soncore_dsp
make build-embed    # same, plus CLAP embeddings (downloads ONNX Runtime once)
make test           # go test ./...
make test-dsp       # go test -tags soncore_dsp ./...
make vet
make rust-test      # cargo test
make rust-test-embed
make web            # build the Svelte UI into internal/webui/dist (needs Node)
make check          # vet + Go tests + Rust tests
make check-dsp      # Rust build + vet + tagged Go tests + Rust tests
```

`go build ./...` and `go test ./...` work without the Rust artifact: the
`internal/dsp` package has a `!soncore_dsp` stub. The real cgo binding is
compiled only with `-tags soncore_dsp`.

Embeddings are a separate, **optional** capability:

* `make build-embed` enables the Rust `embed` feature, which links ONNX Runtime
  statically (no runtime `.so`); the first build downloads ORT.
* The model files are **not bundled** with the source: they are third-party
  data (Apache-2.0, ~156 MB) and update independently. Fetch them with a pinned
  revision and checksum verification:

  ```bash
  make models          # -> ./data/models, verifies SHA-256
  ```

  Then point the server at them (the script prints these lines):

  ```bash
  export SONCORE_EMBED_MODEL="$PWD/data/models/clap-audio.onnx"
  export SONCORE_EMBED_TEXT_MODEL="$PWD/data/models/clap-text.onnx"
  export SONCORE_EMBED_TOKENIZER="$PWD/data/models/clap-tokenizer.json"
  ```

  34 MB audio tower, 121 MB text tower, 2 MB tokenizer. Source:
  `Xenova/clap-htsat-unfused` (converted from LAION CLAP), pinned by commit.
* Without a model the server still works: analysis and acoustic similarity are
  unaffected, and the endpoints fall back automatically.

## Validated on real hardware

Measured on an Intel N150 against the real `/srv/music` library (1,931 audio
files) and a four-track subset for analysis/lyrics:

| Scenario | Result |
|---|---|
| Initial scan — 1,931 files | **41.1 s**, 990 albums, 767 artists, 88 genres, 0 failures |
| Unchanged rescan | **56 ms** |
| Range request `bytes=1000-1999` | `206`, exactly 1,000 bytes |
| Cover extraction + 400 px resize | ~107 ms first hit, ~1 ms cached, immutable `ETag` |
| FLAC → MP3 128k | **3,120,849 bytes / 128.2 kbps** (194.8 s track) |
| Analysis, 5:52 FLAC @44.1 kHz | **1.05 s** (~335× realtime) |
| Analysis, 4:57 FLAC @96 kHz | **1.46 s** (~203× realtime) |
| Analysis, 3:27 MP3 | **0.57 s**, 128.2 BPM (matches the track) |
| LUFS across three masters | −14.1 / −10.8 / −6.6 |
| Lyrics, embedded plain text | returned as untimed lines (`synced:false`) |
| Lyrics, LRCLIB | synced, persisted, served from cache afterwards |
| Lyrics, miss | negative row; no provider call inside the 14-day TTL |
| `.opus` track | recorded as `unsupported:opus`, not retried |
| Similarity, 20-track library | 20 vectors; same-album neighbours rank first for ambient/orchestral seeds |
| `findSonicPath` | honest multi-hop path with per-hop transition scores |
| `sqlite-vec` kNN | in-process `vec0` query, no external service |
| CLAP embedding, 3-window average | **1.2 s/track** in release, unit-length, bit-identical on repeat |
| CLAP separation (same album vs cross-genre) | **0.953 vs 0.844** |
| Mel pipeline vs reference implementation | max **0.01 dB**, correlation **1.000000** |
| CJK search (`류진`), index buckets | matches; non-Latin artists bucket to `#` |

## Deployment

A hardened systemd unit and NGINX reverse-proxy snippet are in
[deploy/](deploy/). The intended topology is:

* Soncore bound to `127.0.0.1:4533`,
* NGINX terminating TLS and disabling response buffering for audio,
* `/srv/music` mounted read-only, `/var/lib/soncore` writable.

```bash
install -m 0755 bin/soncore /usr/local/bin/soncore
install -d -o soncore -g soncore /var/lib/soncore
install -m 0644 deploy/soncore.service /etc/systemd/system/
install -m 0640 deploy/soncore.env.example /etc/soncore/soncore.env
systemctl daemon-reload && systemctl enable --now soncore
```

## Repository layout

```
cmd/soncore/                 entrypoint, bootstrap, graceful shutdown
internal/analyzer/           DSP worker pool, backfill, skip/failure handling
internal/api/opensubsonic/   envelope, routing, handlers, Web UI login
internal/artwork/            embedded/folder cover extraction + resize cache
internal/auth/               token/legacy/API-key/basic, Argon2id, AES-GCM, JWT
internal/config/             env loader, secret-key resolution
internal/db/                 connection, embedded migrations, queries, features
internal/dsp/                cgo binding to the Rust crate (build-tagged) + stub
internal/lyrics/             waterfall service, LRCLIB/NetEase/QQ, LRC parsing
internal/scanner/            walker, tag reader, ffprobe, worker pipeline
rust/soncore_dsp/            synchronous DSP/ML compute crate
deploy/                      systemd unit, env example, NGINX config
docs/                        architecture, decisions, development log
```

## Web UI

The UI is a Svelte 5 single-page app compiled into the binary:

```bash
make web     # npm build -> internal/webui/dist
make build   # embeds it
```

* **Vibe Home** — prompt bar with chips, mix preview showing what the parser
  applied, save-as-mix, a **For You** shelf of self-updating playlists, and a
  "jump back in" shelf.
* **Library** — tracks with BPM/key/quality badges, plus album and artist views.
* **Smart Mixes** — list, create, and edit (diversity / energy / BPM) with a
  regenerated track list and per-transition key and tempo deltas. **Publish to
  Subsonic** turns a mix into a real playlist that Symfonium can play, with an
  optional refresh cadence (manual / hourly / 6 h / daily).
* **Now Playing** — immersive cover, ambient colour extracted from the artwork,
  acoustic metadata, and time-synced lyrics with click-to-seek.
* **Cover art** — embedded picture, then a case-insensitive folder image, then
  (optionally) Deezer/iTunes; results are cached on disk.
* **Telemetry** — library coverage, recent plays with completion and skip
  flags, completion leaderboard, skip rate.
* **For You** — up to ten generated playlists with covers, a one-line reason
  each ("Because you played IVE…"), On Repeat, skip vetoes and star boosts.
* **Connections** — link your account to Last.fm; plays are queued, retried and
  submitted exactly once.
* **Users** (admin) — create accounts for the web app and Symfonium, generate
  or reset passwords, toggle admin/disabled. Each account has its own listening
  history and recommendations, and a new account gets its first playlists
  generated within seconds of creation.

Playback uses a single `<audio>` element with `navigator.mediaSession`
(hardware media keys, lock screen), scrobbling at start and at 50%/240 s, and a
quality selector that switches between direct play and Opus transcode.

## License

Soncore is licensed under the **GNU Affero General Public License v3.0**
(AGPL-3.0). You can run it, modify it and self-host it freely; if you run a
modified version as a network service, you must offer those users its source.
See [LICENSE](LICENSE).

The CLAP model files are not part of the AGPL source: they are Apache-2.0 data
published by LAION (ONNX conversion by Xenova) and are downloaded at install
time, not redistributed here. Third-party components and their licences are
listed in [THIRD_PARTY.md](THIRD_PARTY.md); `make notices` generates the full
notice bundle to ship with a binary release.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Commits are signed off under the DCO,
and the rules in [AGENTS.md](AGENTS.md) are enforced by review.

## Documentation

* **[PROJECT.md](PROJECT.md) — the complete project in one document: goals, architecture, every subsystem, quirks, status, roadmap. Start here.**
* [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) — system design and runtime flows
* [docs/DECISIONS.md](docs/DECISIONS.md) — architecture decision records (ADRs)
* [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md) — milestone status, verification, next steps
* [docs/WEBUI.md](docs/WEBUI.md) — Web UI design: stack verdict, visual language, routes, dock spec
* [soncore.net](https://soncore.net) — landing page (source in [site/](site/))
* [docs/BACKLOG.md](docs/BACKLOG.md) — deferred work, including romanised/CJK search
* [AGENTS.md](AGENTS.md) — invariants and conventions for contributors (human or AI)

## Security notes

* Subsonic token auth requires the server to verify `md5(password + salt)`, so
  plaintext passwords are sealed at rest with AES-256-GCM under
  `SONCORE_SECRET_KEY`. A stolen database without the key is useless.
* Keep the process bound to loopback and terminate TLS at NGINX.
* Legacy `p=` is plaintext by design and is rejected over cleartext HTTP unless
  `SONCORE_ALLOW_INSECURE_LEGACY=true`. All three wire spellings are accepted
  over HTTPS: `p=enc:<hex>` (what OpenSubsonic clients send), bare hex, and raw
  plaintext.
* `internal/auth.Authenticator` is the single seam for future scoped device
  keys, OIDC/Authelia forward-auth, and rate limiting.
