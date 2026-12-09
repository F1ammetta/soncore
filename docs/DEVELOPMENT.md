# Development status

Last updated: 2026-12-08. This is the working log: what is done, what is
verified, and what comes next. For a single coherent description of the whole
system, read [PROJECT.md](../PROJECT.md). Architecture lives in
[ARCHITECTURE.md](ARCHITECTURE.md); rationale in [DECISIONS.md](DECISIONS.md).

## Milestone tracker

| Milestone | Scope | State |
|---|---|---|
| **M1** | Go control plane: config, schema, auth, scanner, streaming, OpenSubsonic API | ✅ Complete, verified on real library |
| **M2** | Rust DSP via cgo + analysis persistence + lyrics waterfall | ✅ Complete, verified on real library |
| **M3** | ONNX CLAP/MERT, `sqlite-vec`, similarity endpoints | ✅ Complete: sqlite-vec, acoustic vectors, CLAP embeddings, all four endpoints. MERT deferred (B-7) |
| **M4** | Vibe engine + Web UI | ✅ Complete (mix engine, session API, embedded Svelte client, acoustic map) |

---

## M1 — complete

### Delivered

**Foundation**

* Environment-driven config with validated defaults (`internal/config`).
* Persistent 32-byte master key: `SONCORE_SECRET_KEY` or `data/secret.key`
  (mode `0600`), accepting hex/base64/raw.
* Embedded, append-only SQLite migrations (`0001`, `0002`) with
  `schema_migrations` bookkeeping.
* WAL, foreign keys, 10 s busy timeout, immediate write transactions.

**Auth**

* Subsonic token auth (`u`, `s`, `t = md5(password + salt)`).
* Legacy `p=` (hex or plaintext), HTTPS-only unless explicitly overridden.
* API keys (`apiKey=`, `X-ND-Authorization`, `Authorization: Bearer`), stored
  as SHA-256 hashes.
* HTTP Basic.
* Argon2id for Web UI login; AES-256-GCM vault for Subsonic passwords.
* HS256 JWT session cookies; `POST /api/webui/login`, `/logout`, `GET /me`.
* `getOpenSubsonicExtensions` deliberately unauthenticated.

**Library**

* Recursive walk with a skip-list (`@eaDir`, `.git`, recycle bins, ...).
* Fast pass keyed on `(path, mtime, size)`.
* Tags via `dhowden/tag`; duration/bitrate/rate/channels/bit-depth via
  `ffprobe`.
* Deterministic UUIDv5 IDs.
* Bounded parse workers (`NumCPU/2`) → single SQLite writer.
* Prune of deleted tracks, orphan albums, and artists.
* Cover extraction (embedded → `cover/folder/front/album.*`) with ffmpeg
  resize cache.

**OpenSubsonic 1.16.1**

* System: `ping`, `getLicense`, `tokenInfo`, `getOpenSubsonicExtensions`,
  `getMusicFolders`, `getScanStatus`, `startScan`.
* Browse: `getIndexes`, `getMusicDirectory`, `getArtists`, `getArtist`,
  `getAlbum`, `getSong`, `getGenres`, `getAlbumList`, `getAlbumList2` (all
  ordering modes), `search2`, `search3`.
* Media: `stream`, `download`, `getCoverArt`, `getTranscodeDecision`,
  `getTranscodeStream`.
* Annotations: `star`, `unstar`, `setRating`, `scrobble`, `reportPlayback`,
  `getStarred`, `getStarred2`, `getRandomSongs`, `getSongsByGenre`,
  `getTopSongs`, `getNowPlaying`.
* Queues: `getPlayQueue`, `savePlayQueue` + `*ByIndex` aliases.
* Playlists: full CRUD.
* JSON + XML envelopes; empty optional arrays omitted.

**Operations**

* Hardened systemd unit (`ProtectSystem=strict`, read-only library, single
  writable data dir).
* NGINX reverse-proxy config with `proxy_buffering off` for audio.
* `/healthz`, structured `slog` logging, graceful shutdown (30 s drain).

### Verified on real hardware (Intel N150, `/srv/music`)

| Scenario | Result |
|---|---|
| Initial scan — 1,931 audio files | **41.1 s**, 990 albums, 767 artists, 88 genres, 0 failures |
| Unchanged rescan | **56 ms** (fast pass, no tag/probe work) |
| Range request `bytes=1000-1999` | `206`, exactly 1,000 bytes, correct `Content-Range` |
| Cover extraction + 400 px resize | ~107 ms first hit, ~1 ms cached, immutable `ETag` |
| FLAC → MP3 128k | **3,120,849 bytes / 128.2 kbps** for a 194.8 s track |
| CJK search (`류진`) and index buckets | matches; non-Latin artists bucket to `#` |

### Fixes made during verification

* `recent` / `frequent` album-list SQL: removed an invalid
  `SELECT * FROM (albumSelect)` wrapper.
* Empty XML wrappers (`openSubsonicExtensions`, `genres`, `artists`,
  `albumArtists`) removed via `ExtensionList` and dropped empty arrays.
* `bitRate` converted from bits/s to kbps at the probe boundary.
* Transcode: added `-vn` after embedded FLAC cover art inflated an MP3 stream
  from 3.1 MB to 7.8 MB (128 → 177 kbps).

---

## M2 — complete

### Rust compute plane (`rust/soncore_dsp`)

* `Cargo.toml`: `symphonia` (all formats), `rustfft`, `ebur128`;
  `crate-type = ["staticlib", "rlib"]`; `panic = "unwind"` (needed by
  `catch_unwind`).
* `build.rs`: cbindgen generates `include/soncore_dsp.h`.
* `src/lib.rs`: `#[repr(C)] SoncoreAnalysis`, `soncore_analyze_track`,
  `soncore_free_analysis`, `soncore_dsp_version`, panic containment, Camelot
  mapping.
* `src/decoder.rs`: symphonia decode loop, EBU R128 integrated loudness, peak,
  mono downmix, **streaming linear resampler** to 11,025 Hz, 600 s cap.
* `src/dsp.rs`: one STFT pass (1024 window / 256 hop) → spectral flux →
  autocorrelation BPM; chroma → Krumhansl-Schmuckler key; centroid, 85%
  rolloff, ZCR, band ratios → energy/brightness/acousticness/vocal heuristics.
* `src/embedder.rs`: M3 placeholder.

### Go side

* `internal/dsp`: cgo binding (`//go:build soncore_dsp`) plus a stub and a
  no-cgo variant. `ErrUnsupported` marks formats the decoder cannot handle.
* `internal/db`: `0003_audio_feature_details.sql` (confidences, raw spectral
  values), `0004_features_staleness_trigger.sql` (delete stale rows when
  `file_mtime` changes), `UpsertAudioFeatures`, `GetAudioFeatures`,
  `TracksNeedingAnalysis`, `CountTracksNeedingAnalysis`.
* `internal/analyzer`: bounded worker pool, lossy enqueue, batched backfill,
  per-track error isolation, unsupported-format skip rows, stats snapshot.
* Scanner `OnIndexed` hook → analyzer (non-blocking).
* `cmd/soncore`: analyzer lifecycle (`Start`, backfill, `Stop` on shutdown).
* `internal/lyrics`: waterfall service plus providers.
  * `embedded` tag → `.lrc` sidecar → cached row → `lrclib` → `netease` → `qq`.
  * Positive results persisted in `track_lyrics`; misses cached for 14 days.
  * Single-flight per track, 6 s per provider, configurable chain.
  * Title-variant fallback (`(Tcherere Tchê, Tchê)`, `- Remastered`,
    `feat. X`) because exact lookups fail on decorated titles.
  * Plain (unsynced) lyrics are emitted as untimed lines so clients still
    render them.
* `Makefile`: `build` (stub) and `build-dsp` (Rust + `-tags soncore_dsp`),
  `check` / `check-dsp`.
* Migration path: existing databases pick up `0003`/`0004` automatically.

### Verified

| Scenario | Result |
|---|---|
| `cargo test` | **10/10** (resampler, silence, pure tones, key profiles, Camelot) |
| `cargo clippy --all-targets -- -D warnings` | clean |
| 5:52 FLAC @44.1 kHz stereo | analyzed in **1.05 s** (~335× realtime) |
| 4:57 FLAC @96 kHz stereo | analyzed in **1.46 s** (~203× realtime) |
| 3:27 MP3 | analyzed in **0.57 s**, 128.2 BPM (track's actual tempo) |
| 3:14 FLAC | analyzed in **0.51 s** |
| LUFS sanity | −14.1 / −10.8 / −6.6 LUFS across three masters |
| Whole mini-library | 4/4 tracks persisted with BPM, Camelot key, LUFS, energy, brightness, acousticness |
| Unchanged rescan | no re-analysis (backfill finds nothing) |
| `touch` a file | staleness trigger deletes features, track re-analyzed |
| `.opus` file | recorded as `unsupported:opus`, not retried |
| Lyrics, embedded plain text | returned as untimed lines (`synced:false`) |
| Lyrics, LRCLIB synced | `Balada Boa` → `lrclib`, `synced:true`, 6,471-byte structured payload |
| Lyrics, miss | negative row written, no provider call inside the TTL |
| Go tests, stub build | pass |
| Go tests, `-tags soncore_dsp` | pass |

Expected whole-library cost on the N150: ~130 h of audio at ~300× realtime is
roughly **25–30 min of single-worker analysis**, bounded around 26 MB RSS for
the largest allowed track (600 s at 11,025 Hz mono).

### Known gaps

* **No Opus/APE/WavPack decoding.** symphonia 0.5 has no Opus decoder, so
  those files are stored as `unsupported:<ext>` and skipped. An ffmpeg decode
  fallback is the planned remedy if a real library needs it.
* **BPM octave errors** are possible on sparse or rubato material; the
  confidence field lets downstream code discount low-confidence estimates.
* **NetEase/QQ are unofficial.** Their endpoints can break or rate-limit; the
  waterfall treats failures as not-found. LRCLIB is the primary source.
* **No git repository** in this working tree; everything is uncommitted files.

---

## M3 — complete

### The similarity substrate

The whole sonic path is live on hand-crafted acoustic features, so the
endpoints, storage and clients work before any model is downloaded:

* **`sqlite-vec` compiled in** (`asg017/sqlite-vec-go-bindings`, v0.1.7) and
  registered at driver init. No `.so` to install.
* **`track_vectors`** is a `vec0` table (`FLOAT[22]`, TEXT primary key).
  Deletion is wired with triggers so a removed track or a deleted feature row
  removes its vector — vec0 has no foreign keys.
* **`internal/similar`** projects features into a unit-length 22-dim vector:
  tempo, energy, brightness, acousticness, vocal presence, loudness, dynamic
  range, centroid, rolloff, ZCR, key (cos/sin), mode, peak, plus **8
  octave-band shares**.
* **Timbre bands** were added to the DSP kernel in this milestone: relative
  energy per octave band (40 Hz – 6 kHz), normalised to sum to 1, so it is
  loudness-invariant. This is what separates two equally loud tracks from
  different genres.
* **Analysis versioning**: `track_audio_features.analyzer_version` +
  `db.AnalyzerVersion`. Rows from an older kernel are deleted at boot and
  recomputed, so adding a descriptor cannot leave permanently half-filled
  rows.
* **Vector backfill** at boot rebuilds embeddings from stored features without
  re-decoding audio.

### Done: the endpoints

| Endpoint | Response |
|---|---|
| `getSonicSimilarTracks` (ext) | `sonicMatch[]` with `entry` + `similarity` |
| `findSonicPath` (ext) | `sonicMatch[]`, starts at `startSongId`, ends at `endSongId` |
| `getSimilarSongs2` / `getSimilarSongs` | `similarSongs2` / `similarSongs` |

The `sonicSimilarity` extension declaration was previously aspirational; it is
now backed by both extension endpoints.

### Verified

| Check | Result |
|---|---|
| Rust `cargo test` | **12/12** (adds band-share octave + loudness-invariance) |
| `cargo clippy --all-targets -- -D warnings` | clean |
| 20-track / 5-album library | 20 analysed, 20 vectors, scan 670 ms |
| Upgrade from dim-14 vectors | 20 rows invalidated, re-analysed, vectors rebuilt |
| `getSonicSimilarTracks` | returns full `Child` entries, seed never included, scores descending |
| Same-album ranking | ambient/orchestral seed → same album first; rock seed → same album third |
| `findSonicPath` | Brianstorm → Dawn of the First Day: honest 2-hop path, transition 0.668 |
| `getSimilarSongs2` without a vector | falls back to album/artist neighbours |
| XML + JSON | both envelopes render `sonicMatch` correctly |
| Stub build (`go test ./...`) | passes, endpoints degrade to fallbacks |

### Limitation of the acoustic space (and how it was resolved)

Hand-crafted descriptors are **coarse**: two tracks that are equally loud,
equally bright and similarly fast look alike even when one is guitar rock and
the other is synth pop. Observed similarity clustered in 0.87–0.99, and a
K-pop track outranked a same-album rock track.

That is the gap CLAP closes (below); the acoustic space is kept as the
always-available fallback for libraries with no model.

### Done: CLAP embeddings

* **ONNX Runtime is statically linked** via `ort` behind the cargo `embed`
  feature; `ldd` shows no `onnxruntime`, so the single-binary rule holds. Costs
  ~40 MB and `-lstdc++` in the cgo flags. Verified before committing to it.
* **`tract` was rejected** after testing: it cannot load this export
  (BatchNormalization / PermuteAxes shape unification fails on symbolic dims).
* **`src/embed.rs`**: 48 kHz / 10 s windows, reflect padding, periodic Hann,
  FFT 1024 / hop 480, 64 Slaney mel filters (50 Hz – 14 kHz), `10*log10`,
  `[1, 1, 1001, 64]` into the tower, 512-d out, L2 normalised.
* **f64 STFT.** With f32 the roundoff floor was ~-53 dB, above the true energy
  of the top mel bands — 8 of 64 bands were arithmetic noise. Caught by
  diffing against the reference implementation, not by listening.
* **Three fixed windows** (30 s / 75 s / 120 s) mean-pooled, so re-analysis is
  deterministic; HuggingFace's `rand_trunc` is not.
* **`track_vectors_embed`** (`vec0`, `FLOAT[512]`) + `track_embeddings`
  metadata (`model`, `dim`). Embeddings from a different model are deleted at
  boot so incompatible spaces never mix.
* **Preference per request:** endpoints use embeddings when both endpoints have
  them, acoustic vectors otherwise. Covered by tests.
* **Graceful degradation:** no feature, no model, bad model, or a decode error
  all fall back instead of failing startup.

### Verified: embeddings

| Check | Result |
|---|---|
| Rust tests (default / embed) | **12 / 16** passing, clippy `-D warnings` clean |
| Mel vs reference implementation | max **0.01 dB**, correlation **1.000000** |
| Embedding stability | same file twice → cosine **1.0000** |
| Separation, same album vs cross-genre | **0.953 / 0.844** |
| Cost per track (release) | **1.2 s** (3 windows incl. decode) |
| Binary | 55 MB, no `libonnxruntime` in `ldd` |
| Endpoints with embeddings | same-album neighbour ranked first, `findSonicPath` valid |
| Endpoints without a model | unchanged, acoustic fallback |

### Remaining in M3

Nothing blocking. Left as backlog:

* MERT embeddings (B-7) — a second ~300 MB model for marginal gain over CLAP.
* Model download/verify helper, so operators do not hand-place ONNX files.
* Score calibration/whitening (B-5), only meaningful once real embedding data
  exists in quantity.

## M4 — MVP complete

Design: [WEBUI.md](WEBUI.md). Backend and an MVP frontend are implemented.

### Done: backend

* **Embedded SPA + fallback.** `internal/webui` serves `dist/` from memory with
  immutable caching for hashed assets and `no-cache` for HTML. Mounted *after*
  `/rest`, `/api` and `/healthz`; a test asserts `/rest/ping` never returns
  `index.html`. A placeholder page ships until `make web` produces a build.
* **Session API.** `/api/*` validates the `soncore_session` JWT cookie and puts
  the claims in the request context. Mutations require
  `Content-Type: application/json`, which a cross-site form cannot send.
* **Telemetry.** `/api/library/tracks` and `/api/tracks/{id}` return BPM,
  Camelot key, LUFS, energy/brightness/acousticness/vocal, rounded for display.
  `db.Track`/`Album`/`Artist` gained JSON tags so the payload is not Go-cased.
* **Mix engine** (`internal/mix`, ADR-034): MMR selection (`diversity` knob) +
  greedy ordering by Camelot adjacency, tempo and energy cost. Every step
  carries `relevance`, `transition`, `keyRelation` and `bpmDelta`.
* **Mix CRUD** over `smart_mixes`, with `GET /api/mixes/{id}` regenerating the
  track list. Mixes load the candidate pool in two queries and pick the
  embedding space when the library has embeddings, acoustic otherwise.
* **Vibe parser** (ADR-035): deterministic artist/keyword/BPM extraction, no
  network and no model. Reports what it applied; flags `unmatched` so the UI can
  offer chips instead of pretending.
* **Stats**: library counters, analysis/embedding coverage, completion
  leaderboards (average completion, not raw plays) and library-wide skip rate.
* **`make web`** builds a future Svelte project into `internal/webui/dist`.

### Verified

| Check | Result |
|---|---|
| Mix engine unit tests | 9 passing (filters, MMR, ordering, Camelot, determinism) |
| API tests | 8 passing (SPA precedence, auth, CSRF guard, telemetry, mix CRUD, vibe, stats) |
| Live 9-track / 3-album library | login, telemetry, vibe preview, stats all correct |
| Vibe prompt `energetic arctic monkeys but smoother` | matched artist, applied `high energy`, 5 ordered tracks |
| SPA | `/` → 200 `text/html`; `/explore/whatever` → app shell |
| `/rest/*` | unaffected (precedence test) |

### Done: the Svelte UI (`web/`)

* Svelte 5 (Runes) + TypeScript + Vite 8 + Tailwind v4, built into
  `internal/webui/dist` by `make web`.
* **App shell**: icon sidebar that expands on desktop, persistent player dock
  (identity / transport / context), right-hand queue drawer.
* **Player store** (`src/lib/player.svelte.ts`): one `<audio>`, queue, shuffle,
  repeat, seek, logarithmic volume, quality switch that reloads in place,
  `navigator.mediaSession` metadata and action handlers, scrobble at start and
  at 50%/240 s, and start-of-play state persisted in localStorage.
* **Vibe Home**: prompt bar + chips, preview with `applied` rules and
  `unmatched` warning, play-all, save-as-mix, jump-back-in shelf.
* **Library**: tracks with Camelot/BPM/quality badges, albums grid, artists.
* **Mix editor**: diversity/energy/BPM controls, save, regenerated list with
  per-transition `keyRelation` and `bpmDelta`.
* **Now Playing**: ambient colour extracted from cover art on a 12×12 canvas,
  acoustic pills, synced lyrics with auto-scroll and click-to-seek.
* **Telemetry**: coverage counters, completion leaderboard, skip rate.
* Global keys: space, shift+arrows (±30 s), `M` mute.

Bundle: **38 kB JS + 6 kB CSS gzipped**, well inside the 150 kB budget.

### Verified

| Check | Result |
|---|---|
| `npm run build` | clean, no warnings |
| `svelte-check` | **0 errors, 0 warnings** |
| Serving | hashed asset `immutable` cache; `/mixes/x` → app shell |
| Session API | `/api/me` 401 without cookie, 200 with |
| Cookie streaming | `/rest/stream` with cookie → **206**, 100 bytes on Range |
| Cover art with cookie | 200 `image/jpeg` |
| Go suite | all packages pass; SPA precedence test still green |

### Analysis corrections (post-deploy)

* **Tempo octave bug fixed.** Autocorrelation at 43 fps could not resolve
  fractional lags (120 BPM = 21.53 frames), and the 70–180 fold doubled slow
  music: a real 67.46 BPM film cue was stored as 134.92 and matched "fast".
  Replaced with a zero-padded tempogram (ADR-037); `AnalyzerVersion` is now 2
  and the library is being re-analysed (~40 min, embeddings preserved).
  Verified on the offending track: **134.95 → 67.07 BPM**, confidence
  0.40 → 0.63.
* **Inspection surface** (ADR-038): `GET /api/tracks/{id}/analysis` (features,
  named 22 components, neighbours) and `POST /api/tracks/{id}/reanalyze`.
* **Embedding staleness trigger** (migration 0008): a changed file now drops its
  embedding, which the old triggers missed — a replaced file would otherwise
  keep matching the previous audio.

### Done: hybrid prompt retrieval (ADR-039)

* `internal/vibe` fuses **metadata**, **library cluster centroids** and **CLAP
  text** with reciprocal rank fusion; the mix engine only orders the result.
  Prompts no longer create numeric filters.
* Matching is word-boundary and stopworded: "night" no longer matches
  *Nightcore*; "live"/"remaster" never seed a match; CJK still matches by
  substring.
* CLAP text tower wired end-to-end (126 MB int8, HuggingFace tokenizer),
  loaded optionally; prompts fall back to metadata when absent.
* Live results (the test library):

  | Prompt | Before | Now |
  |---|---|---|
  "fast" | slow 67 BPM cue | 124–172 BPM, energy 0.7–0.85 |
  "chill late night" | Nightcore artists (substring) | 46–130 BPM, low energy |
  "ethereal forest folk" | nothing matched | sparse ambient, energy 0.07–0.58 |
  "sad piano" | nothing | piano pieces |
  "DOUDOU" | nothing | artist + album + similar |

* Known limit: Japanese prompts are weak (CLAP text training is mostly
  English); metadata matching still contributes.
* **Saved prompt mixes regenerate identically.** A mix stores `prompt_text`
  and now regenerates through the same hybrid retriever (with its own
  `diversity_factor` and any explicit editor ranges) instead of the old
  seed-artist path. Regression test asserts preview == saved, and it was
  verified live (20/20 tracks, same order, same space).

### Done: playlists (Symfonium bridge) and play counting

* `POST /api/mixes/{id}/publish` materialises a mix into `playlists` +
  `playlist_items` (`is_dynamic`, `smart_mix_id`); republishing updates the same
  playlist. `DELETE` unpublishes.
* A 10-minute ticker refreshes published mixes per `refresh_interval_mins`
  (`0` = manual); `POST /api/mixes/{id}/refresh` forces one.
* The mix editor has **Publish to Subsonic**, plus refresh/unpublish and a
  cadence selector.
* Play counting is idempotent (`playback_events.counted` + 30-minute merge):
  scrobble + reportPlayback for one play yields one event, one play.
* The web player now sends `reportPlayback` with `positionMs` on pause and stop,
  so completion and skip detection are real (previously completion was always
  0). `GET /api/history` exposes recent plays; the Telemetry page lists them.
* Verified live: publish → `getPlaylists`/`getPlaylist` return 20 tracks in mix
  order; refresh returns 20; unpublish removes it; a 50% play records
  completion 0.50 and a redundant scrobble does not add a second event.

### Done: self-updating recommendation playlists

* `internal/recommend`: k-means over embeddings (deterministic, seeded) plus
  history-driven `Rediscover` and `Fresh Finds`; playlists are materialised and
  refreshed by a 30-minute scheduler (daily per playlist; Fresh/Rediscover
  6 h, so the same-day rotation is real).
* Naming is based on the tracks actually shown (genre ≥ 25 %, else artist
  ≥ 20 %, else two tags together, else tempo/energy label), so no more
  "For You · Pop 2".
* **Early refresh on new listening.** The 30-minute scheduler regenerates a
  user's set if they have played five distinct tracks (or ten plays) since the
  last generation, in addition to the 24 h / 6 h intervals. Without it, a set
  generated before the account had any history stayed library-shaped for a day.
* Pair names are canonical (`K-Pop & Pop`, never both orders), so two clusters
  can no longer look like duplicates in the playlist drawer.
* Works with scrobble-only clients: repeated plays replace completion for
  `Rediscover`, and plays without positions get half weight in the taste
  centroid. `/api/stats` now reports how many plays carried a position, and the
  Telemetry page warns when coverage is low.
* **Generated from listening (ADR-045).** Clusters are computed inside the
  neighbourhood of your plays (`listeningPool`: nearest `2 × size` of each
  played track) and seeded from played tracks; genre anchors rank listens above
  library size; presets are ordered by similarity to the taste centroid.
  Without history the library's structure is used.
* Taste-weighted k-means: every embedded track stays assignable, but completed
  tracks pull up to 3× on the centroid and skipped ones 0.5×.
* Fixed: name bookkeeping keyed the used-set on the bare label (`k-pop`) but
  checked the display name (`for you · k-pop`), so a cluster and an anchor could
  share a name. A uniqueness test now guards it.
* Genre anchors (tags with ≥ 25 tracks) and semantic presets (CLAP text) fill
  the remaining slots, capped at 2 each and 10 overall.
* **Presets have a quality floor.** Calibrated on the reference library:
  `metal` scored 0.815, `chinese folk` 0.746 — the gate sits at 0.78, so a
  prompt the library cannot back creates nothing. `Chinese Folk` disappeared
  after the gate landed and `Hip-Hop` took the slot.
* Cluster naming falls back to a tag pair ("Pop & K-Pop") before a mood label,
  and never takes a name a genre anchor will claim. CLAP text-prototype naming
  was implemented, measured (best label beat the runner-up by 0.001–0.019, i.e.
  unreliable) and removed.
* Verified live on the test library: 6 generated playlists with unique names;
  after four K-pop plays the clusters became `K-Pop & Pop`, `Rock & Metal`,
  `Uptempo` — each opening with a played artist — the anchors became `K-Pop`,
  `Pop`, and the single preset `Hip-Hop` (Metal is no longer back-filled).
  Refresh stays under 1.5 s.

### Done: prompt/analysis concurrency and playlist scaling (ADR-042/043)

* Audio and text inference use **separate ONNX sessions and mutexes**; ONNX
  Runtime permits one `Environment` per process, so it is created once and
  shared. Prompt latency is ~0.25 s even during a backfill.
* `mix.Params.MaxCandidates` bounds the pool after relevance (400–600 for
  interactive callers); ordering is greedy **plus 2-opt**, which removes the
  end-of-playlist transition cliff.
* `vec0` has no `optimize` command (verified: "table v has no column named v");
  compaction is rebuild/VACUUM.

### Fixed: Symfonium synced "0 tracks"

The client was authenticated (pings OK, playlists visible) but its library
enumerated as empty. The nginx access log showed why:

```
GET /rest/search3.view?query=%22%22&artistCount=500&songCount=0  → 137 bytes
GET /rest/search3.view?query=%22%22&albumCount=500               → 137 bytes
GET /rest/search3.view?query=%22%22&songCount=500                → 137 bytes
```

Symfonium enumerates the library with `query=""` — **two literal quote
characters** — not an empty parameter. `Search3` did `LIKE '%""%'`, matched
nothing, and the sync correctly concluded the library was empty. The search
handler now normalises the enumeration sentinels (`""`, `''`, `" "`, `*`) to an
empty query, which already means "everything" and is paged by the client's
offsets. Replaying the exact requests now returns 500 artists / 500 albums /
500 songs per page, and offsets page through all 1,931 tracks.

Two unrelated bugs found on the way, both fixed:

* `p=enc:<hex>` was rejected (the code hex-decoded the whole string, so `enc:`
  broke decoding). A *correct* password sent this way failed. `enc:`, bare hex
  and plaintext are now accepted over HTTPS.
* `getOpenSubsonicExtensions` no longer advertises `apiKeyAuthentication`: the
  `apiKey` auth parameter exists, but the key-management endpoints do not, so
  claiming the extension could leave a client without usable credentials.

Note: the `auth failed` lines at 00:26/00:29 came from a stale Symfonium
profile sending `u=test&p=test`, not from the account being tested.

### Fixed: duplicate generated playlists in clients

* Recommendation keys can disappear for a refresh (preset gating, cluster
  dedupe, thresholds). The return used to mint a new random playlist id, so
  clients imported another copy each time. `recommendation_playlist_ids` now
  remembers the id per `(user, kind, key)` even across deletion, falling back to
  a deterministic UUIDv5 for keys never seen. Cluster names are now stable slots
  (`For You · Mix 1`…), because Symfonium's duplicate check is name-based; the
  descriptive label moved to the reason. Tests cover delete/recreate and legacy
  random ids.

### Done: cover art fallback and Last.fm scrobbling

* Folder art lookup is case-insensitive; missing albums fall back to Deezer
  then iTunes with album/artist validation and a 7-day negative cache.
  Reference library: 988/991 albums now resolve; the rest are not in either
  catalogue.
* Last.fm linking (`/connections`), sealed session keys, a retrying
  `scrobble_queue`, and exactly-once submission via `RecordScrobbleCounted`.
  Verified live: `last.fm scrobbling enabled`, connect returns a real token
  URL, callback redirects, tests cover retries and idempotency.

### Done: play-centric clusters, co-listening, energy arc

* Clusters are computed over the **played tracks** (k-means on your history,
  expanded to nearest library tracks), so a new genre with a few plays claims
  its own playlist. Falls back to library clustering below five plays.
* A session co-listening graph (session id, or <30 min gaps) adds up to +0.18
  to the prior of artists you actually play together.
* Cluster playlists are reshaped into an energy arc with harmonic-preserving
  swaps.
* Evaluation: held-out recall (70 % on the synthetic library) plus the existing
  determinism, naming and suppression tests.

### Done: covers, On Repeat, reasons, and signal quality

* Generated playlists emit OpenSubsonic `coverArt` (2×2 album collage, Go
  composition, disk-cached), `readonly` and `validUntil`. Verified live:
  640×640 JPEG.
* **Symfonium cover fix.** It requests `pl-<playlistId>` and ignores the
  content-hash suffix we originally returned, so the parser read a UUID group
  as a hash and answered with a 173-byte error. The bare id is now accepted
  (hashed ids still work for the web UI), served with `must-revalidate` + ETag
  instead of an immutable cache. Verified with Symfonium's exact token and
  URL: 200, image/jpeg, 640×640.
* `On Repeat` (≥ 3 starts in 30 days) is the "you keep playing this" slot.
* Every generated playlist writes a one-sentence `reason` into its playlist
  comment, so Symfonium explains it; the web shelf shows the same text.
* Two recent skips or a one-star rating remove a track from generated
  playlists for 14 days; stars add to the selection prior; play influence
  decays with a 14-day half-life.
* Pair names are canonical, and On Repeat/Fresh/Rediscover refresh every 6 h.

### Done: user management (admin)

* `GET/POST /api/users` and `PATCH/DELETE /api/users/{id}`, admin-only and
  CSRF-protected by the same JSON-content-type rule as every mutation.
* Creating an account writes **both** credential forms — Argon2id for the web
  app and the vault-sealed plaintext for Subsonic token auth — so a new user
  works in Symfonium immediately. Verified in a test: created user → `/rest/ping`.
* Guards: no self-disable, no self-demotion, no self-delete, no removing the
  last enabled admin; usernames are unique case-insensitively; passwords are
  minimum 8 characters.
* Sessions are re-checked against the DB on every `/api` request, so disabling
  an account kills its live cookie immediately and a demoted admin loses the
  Users page without signing in again.
* UI: `/users` in the sidebar for admins, with a generator for passwords,
  inline reset (copy button) and enable/disable/admin/delete actions.
* Creating a user kicks off recommendation generation in the background, and
  the 30-minute scheduler now bootstraps any user with zero playlists (it used
  to do that only at process start, so accounts created later stayed empty
  until a restart).

### Done: a readable acoustic map

* Robust 2nd–98th-percentile axis scaling (outliers clamp to the border) so the
  dense core gets the canvas.
* PC1/PC2 explained variance and axis labels from the strongest analysed-feature
  correlation, so the projection does not pretend to be a metric map.
* Deterministic k-means on the **full** vectors; cluster colours, hulls and
  region labels, disambiguated with a second genre or artist.
* Low zoom uses alpha accumulation (density without a regular grid); high zoom
  shows individual points and track labels.
* Neighbours come from the map's own space and are drawn as seed→neighbour
  lines; the panel is a side column on desktop and a compact card on phones.
* Fit/focus, a full list fallback, keyboard pan/zoom/select, and a search
  filter.

### Done: private playlists and anchor-named clusters (ADR-056/057)

* **Playlist reads are owner-scoped.** `getPlaylist` used a bare id lookup, so
  any authenticated account (including another admin) could read a playlist it
  did not own. `GetPlaylistFor` now filters on `user_id` and reports a foreign
  id as `ErrNotFound`; `getPlaylists` already filtered. A test creates a
  playlist as alice and checks that both a normal user and a second admin get
  error 70, while the owner still reads it.
* **Genre anchors and semantic presets removed.** On the four-account live
  install the `For You · Hip-Hop/K-Pop/Pop/Metal` shelves were 30/30 identical
  for every account; only the cluster mixes differed. Recommendations are now
  clusters + Fresh/Rediscover/On Repeat only. The old `genre:*`/`preset:*` rows
  are deleted by the next refresh. The CLAP text tower stays in vibe search.
* **Cluster count follows the data.** `autoClusterCount` uses
  `clamp(round(sqrt(evidence/8)), 2, 6)` instead of a fixed three; `Options.
  Clusters` still overrides. Picking k from silhouette/intersection quality is
  B-16.
* **Anchor names.** A cluster is named after the artist supplying ≥ 40 % of
  its seed plays (when that artist is also in the final playlist), else by
  genre ≥ 25 %, artist ≥ 20 %, tag pair, or tempo/energy. The name is frozen
  per slot on refresh so name-keyed clients do not see a new playlist; legacy
  `For You · Mix N` rows are renamed once. Multi-modal artists and qualifiers
  are B-17.
* Tests: `TestAutoClusterCount`, `TestClustersUseAnchorNamesNotSlots`,
  `TestClusterNamesUseDominantSeedArtist`, `TestRefreshRenamesLegacyMixSlots`,
  `TestRefreshKeepsAnAnchorName`, `TestGenerateCreatesNoLibraryShelves`, and
  `TestPlaylistReadsAreScopedToTheOwner`.

### Done: external listening history import

* **`soncore import lastfm`** loads a Last.fm CSV export into
  `playback_events` for one account, so the recommenders see more than the
  plays the server itself recorded. The command works on the database file and
  exits; it never starts the server and never loads the runtime config.
* **Only library-resolvable plays are imported.** A play is kept when its title
  and artist credit match a track in the catalogue. A title match alone is
  rejected: a two-year export is full of songs the library does not have, and
  Last.fm reuses titles across artists ("Supernatural" by NewJeans and ITZY,
  "CRAZY" by LE SSERAFIM and "Crazy" by Gnarls Barkley). Wrong attribution
  corrupts taste, which is worse than importing fewer plays. On the reference
  export 48.5 % of 19,374 plays matched, 4.8 % of them through a collaborator
  credit the library tags but the export does not.
* **Bare scrobbles.** Imported rows carry `played_ms = 0`: an export proves a
  play, not a position. `session_id` stays empty so co-listening is grouped by
  timestamp gaps. Global `tracks.play_count` is untouched — it is not per-user.
* **Idempotent.** Event ids are `h` + a SHA-1 of (user, track, timestamp), and
  a play within 60 s of an existing play of the same track is treated as the
  same listen. Soncore's own plays are in the export (it scrobbles to Last.fm),
  and on the live database their timestamps match the export exactly. Clearing
  is equally id-based: `--undo` deletes only `h…` rows for that user.
* Tests: `TestParseLastFM*` (header by name, BOM, headerless, bad rows),
  `TestMatcher` (exact, folding, collaborator credits, repeated titles,
  different recording), `TestImportPlaybackEventsIsIdempotent`, and
  `TestImportPlaybackEventsSkipsPlaysAlreadyRecorded`.

### Remaining

1. Self-service password change (admins can already reset any password).
2. Seeded UMAP and persisted `map_x`/`map_y` for stable coordinates across
   scans (B-10).
3. Browser automation for the UI.
4. ffmpeg PCM fallback for Opus/APE/WavPack analysis (B-2).

---

## Releasing

```bash
make release VERSION=0.1.0
```

First merge `develop` into `main` (or open a `develop` → `main` PR) and bump
the version references on `main`. This requires a clean `main` that matches
`origin/main`, with `site/index.html` (`softwareVersion`) and `AGENTS.md`
(`Current state`) already updated to the release version; it tags the version
and pushes the tag. The Release workflow then builds DSP+embeddings binaries on
native amd64 and arm64 runners, packages each with the licence and third-party
notices, generates `SHA256SUMS.txt`, and publishes the GitHub release. Tags are
protected against update/deletion by a repository ruleset.

Both legs are pinned to Ubuntu 24.04 so the tarballs share a glibc 2.39
baseline; the workflow fails if the linked binary references a newer
`GLIBC_*` symbol. `Dockerfile` and `compose.yml` build the same binary on
Ubuntu 24.04; the image carries its own libc, so it runs on older hosts.

The `Container` workflow publishes a multi-arch image to GHCR
(`ghcr.io/f1ammetta/soncore`): `latest`, `vX.Y.Z` and `X.Y.Z` on tags, `edge`
on `main`, and `test` for a manual dispatch on another branch. It builds each
architecture on its native runner, then creates the manifest from the two
digests.

## How to work on the project

### Branch model

`main` is the release branch; `develop` is the integration branch.

- Day-to-day work commits to `develop`. Use a short-lived topic branch
  (`feat/...`, `fix/...`, `docs/...`) only when a change needs isolation.
- Keep `develop` within roughly one release or one week of `main`; merge
  `main` into `develop` after a release or hotfix.
- Merge `develop` into `main` for a release or a coherent milestone. The release
  version bump happens on `main` through a small PR, then `scripts/release.sh`
  tags it.
- Hotfixes branch from `main`, merge to `main`, then merge `main` back into
  `develop`.
- Never tag `develop`, never force-push `main` or `develop`, and do not delete
  `develop` when merging it into `main`. The repository's "automatically delete
  head branches" setting is off on purpose: with it on, merging a `develop` PR
  deletes `develop` no matter what `gh pr merge` was told.

`main` remains the default branch and the only branch that publishes releases
and container tags.

### Build and test

```bash
make build                  # pure Go binary (DSP stub)
make build-dsp              # Rust staticlib + Go linked with -tags soncore_dsp
make test                   # go test ./...
make test-dsp               # go test -tags soncore_dsp ./...
make vet
make rust-test              # cargo test
make check                  # vet + Go tests + Rust tests
make check-dsp              # Rust build + vet + tagged Go tests + Rust tests
```

### Definition of done for a change

1. `go vet ./...` clean.
2. `go test ./...` passing without the Rust tag.
3. `go test -tags soncore_dsp ./...` passing when the compute plane is involved.
4. `cargo test` + `cargo clippy --all-targets` clean if Rust changed.
5. Real-library smoke test for anything touching scan, stream, analysis, or
   lyrics.
6. Docs updated: README for user-visible behaviour, DEVELOPMENT for status,
   DECISIONS for a new architectural choice, ARCHITECTURE for runtime design.
7. No new dependency without a note in DECISIONS.

### Adding an OpenSubsonic method

1. Add the handler to `internal/api/opensubsonic/handlers_*.go`.
2. Register it in `Handler.routes` (`router.go`).
3. Add/extend DB queries in `internal/db`.
4. Add a test in `internal/api/opensubsonic/api_test.go`.
5. Verify both `f=json` and `f=xml`.
6. Update the endpoint list in README and this file.

### Adding a schema change

1. New file `internal/db/migrations/000N_description.sql`.
2. Never edit an applied migration.
3. Add queries and tests.
4. Update the data-model table in ARCHITECTURE.md.

### Adding a DSP feature

1. Add the field to `SoncoreAnalysis` in `lib.rs`.
2. Fill it in `analyse`.
3. Rebuild so cbindgen regenerates the header.
4. Mirror the field in `internal/dsp` and persist it in
   `UpsertAudioFeatures`/`toRow`.
5. Add a Rust unit test with a synthetic signal.
6. Update the docs.

### Adding a lyrics provider

1. Implement `lyrics.Provider` (`Name`, `Fetch`) in a new file.
2. Use `titleVariants` for the query title and return `ErrNotFound` for misses.
3. Register the name in `ProvidersFromNames` and `KnownProvider`.
4. Add an `httptest`-based test with a recorded response body; never call the
   live service from tests.
5. Document it in README/ARCHITECTURE.

### Re-running analysis after a DSP change

Bump nothing by hand — force it in SQL:

```sql
DELETE FROM track_audio_features;
DELETE FROM track_lyrics WHERE source IN ('lrclib','netease','qq','negative');
```

The next start's backfill re-queues everything.

---

## Security and robustness hardening (2026-12-06)

The v0.1.7 architecture audit produced a set of fixes released in v0.2.0:

* Playlist update/delete is ownership-checked; stars and ratings are per-user
  (`user_annotations`), with the legacy global columns attributed to the first
  admin at migration time.
* Web login has a per-IP/username limiter plus a two-slot Argon2 semaphore.
  Session tokens carry `session_version`, so a password change (or disabling an
  account) revokes outstanding cookies.
* The database and WAL sidecars are forced to `0600`; the process umask is
  `0077`.
* Analysis backfill runs after every scan and every two minutes; permanent
  decode failures are recorded as skips instead of being retried forever.
* The scanner refuses to prune when the music root yields no files or loses
  more than 80 % of the library (`SONCORE_ALLOW_MASS_DELETE=true` overrides).
* `maxBitRate` is honoured for same-format streams, transcodes are capped at
  two concurrent ffmpeg processes, and cover sizes are snapped to a fixed set.
* `indexBasedQueue` is implemented rather than advertised, `now_playing` keeps
  one row per user, and album art revalidates instead of being immutable.
* Recommendations no longer delete existing playlists when generation is
  empty, and fall back to acoustic vectors when CLAP embeddings are absent.
* `/api/explore` answers cache hits before loading vectors and serialises
  projection work; MMR precomputes its penalty instead of recomputing it.

### Known limitations after this pass

These are documented as backlog items rather than silently fixed halfway:

1. **Full-library vector loads remain in vibe and saved-mix generation.** The
   MMR pool, clustering input and explore projection are bounded now, but
   `vibe.Search` and the prompt-less `generateMix` path still deserialize every
   vector before ranking. A 100k-track install needs the `sqlite-vec` candidate
   retrieval in [B-13](BACKLOG.md#b-13-bounded-vector-retrieval-for-vibe-and-saved-mixes).
2. **Repeat listens inside 30 minutes still merge.** Duplicate client reports
   are suppressed, but a track genuinely played twice inside the merge window
   counts once. Splitting them safely needs a per-listen session key from
   clients; see [B-14](BACKLOG.md#b-14-per-listen-session-keys-for-scrobble-deduplication).
3. **Play counters remain library-wide.** Stars, ratings, taste and
   `getTopSongs` are per user; `tracks.play_count`/`skip_count` and
   `sort=plays` are still aggregate. The per-user projection is
   [B-15](BACKLOG.md#b-15-per-user-play-counters).

## Backlog

Work that is designed but deliberately not scheduled lives in
[BACKLOG.md](BACKLOG.md). It opens with **romanised/CJK fuzzy search**
(ADR-027): shadow `search_text` columns populated by a Rust transliteration
kernel, so `ryujin` finds `류진` and `zhou jielun` finds `周杰倫` without any
client change. It is queued after M3 because it touches the same schema and
ranking surface that embeddings will change.

---

## Verification on the reference library

Measured on an Intel N150 against `/srv/music` (1,931 audio files) and a
four-track subset for analysis/lyrics:

| Scenario | Result |
|---|---|
| Initial scan — 1,931 files | **41.1 s**, 990 albums, 767 artists, 88 genres, 0 failures |
| Unchanged rescan | **56 ms** |
| Range request `bytes=1000-1999` | `206`, exactly 1,000 bytes |
| Cover extraction + 400 px resize | ~107 ms first hit, ~1 ms cached, immutable `ETag` |
| FLAC → MP3 128k | **3,120,849 bytes / 128.2 kbps** (194.8 s track) |
| Analysis, 5:52 FLAC @44.1 kHz | **1.05 s** (~335× realtime) |
| Analysis, 4:57 FLAC @96 kHz | **1.46 s** (~203× realtime) |
| Analysis, 3:27 MP3 | **0.57 s**, 128.2 BPM |
| LUFS across three masters | −14.1 / −10.8 / −6.6 |
| Lyrics, embedded plain text | untimed lines (`synced:false`) |
| Lyrics, LRCLIB | synced, persisted, then served from cache |
| Lyrics, miss | negative row; no provider call inside the 14-day TTL |
| `.opus` track | `unsupported:opus`, not retried |
| Similarity, 20-track library | same-album neighbours rank first |
| `findSonicPath` | multi-hop path with per-hop scores |
| CLAP embedding, 3-window average | **1.2 s/track**, unit-length, bit-identical on repeat |
| CLAP separation (same album vs cross-genre) | **0.953 vs 0.844** |
| Mel pipeline vs reference | max **0.01 dB**, correlation **1.000000** |
| CJK search (`류진`), index buckets | matches; non-Latin artists bucket to `#` |
| Explore, 1,927 CLAP vectors | **0.44 s**, PC1 18 %, PC2 17 %, 10 clusters |
| Explore, 1,930 acoustic vectors | **0.11 s**, PC1 27 %, PC2 20 %, 10 clusters |
