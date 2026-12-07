# Soncore architecture

This document describes how Soncore is put together and why. Point-in-time
decisions are recorded as ADRs in [DECISIONS.md](DECISIONS.md); milestone
progress lives in [DEVELOPMENT.md](DEVELOPMENT.md).

## 1. Goals and non-goals

### Goals

1. **One process, one binary.** No sidecars, no message queue, no separate
   metadata service. `soncore` plus SQLite is the whole server.
2. **Symfonium-first compatibility.** Every endpoint a native OpenSubsonic
   client needs to connect, sync, browse, search, and play must work exactly
   as the spec says, including JSON *and* XML envelopes.
3. **Better discovery than Navidrome.** Tempo, musical key, loudness, timbre,
   and (in M3) audio embeddings feed similarity, harmonic mixing, and
   behaviour-aware radio.
4. **Runs well on low-power hardware.** Target box is an Intel N150. Scans and
   analysis must be bounded and must never starve streaming.
5. **Boring, auditable internals.** Synchronous code, explicit ownership,
   deterministic IDs, no hidden background magic.

### Non-goals

* Transcoding *quality* leadership — ffmpeg is delegated to.
* Multi-tenant hosting or horizontal scale-out. One library, one database.
* A full tag editor or media manager.
* Async Rust. Ever.

## 2. System topology

```
┌──────────────┐   HTTPS    ┌──────────────┐   HTTP/1.1   ┌─────────────────────────┐
│ Symfonium /  │───────────▶│ NGINX        │─────────────▶│ soncore (single process)│
│ Subsonic app │            │ TLS, proxy   │  loopback    │                         │
└──────────────┘            └──────────────┘              │  ┌───────────────────┐  │
                                                          │  │ Go control plane  │  │
                                                          │  │ chi · goroutines  │  │
                                                          │  │ database/sql      │  │
                                                          │  └─────────┬─────────┘  │
                                                          │            │ cgo        │
                                                          │  ┌─────────▼─────────┐  │
                                                          │  │ Rust compute      │  │
                                                          │  │ symphonia/rustfft │  │
                                                          │  └───────────────────┘  │
                                                          └────────────┬────────────┘
                                                                       │
                                                        ┌──────────────▼─────────────┐
                                                        │ SQLite (WAL) + data/cache  │
                                                        │ /srv/music (read-only)     │
                                                        └────────────────────────────┘
```

The binary links the Rust staticlib directly. There is no IPC, no RPC, and no
shared memory beyond the C ABI call.

## 3. Process model

| Concern | Owner |
|---|---|
| HTTP server, routing, auth, response encoding | Go |
| Goroutine pools, cancellation, timeouts | Go |
| SQLite connection pool, transactions, migrations | Go |
| Filesystem walking, tag/probe parsing | Go |
| ffmpeg/ffprobe subprocesses | Go |
| Audio decode, FFT, BPM/key/loudness/timbre | Rust |
| Embedding inference (M3) | Rust |
| Panic containment at the FFI boundary | Rust |

Go never calls into Rust concurrently from multiple goroutines *within one
call*; each call is self-contained and the Rust side holds no global mutable
state. Parallelism comes from Go running several calls at once, which is safe
because the kernels are pure functions over their inputs.

## 4. Go control plane

### 4.1 Packages

| Package | Responsibility |
|---|---|
| `cmd/soncore` | Config load, logger, DB open, admin bootstrap, wiring, graceful shutdown |
| `internal/config` | Environment parsing, defaults, secret-key resolution |
| `internal/db` | SQLite open/migrate, models, all SQL |
| `internal/auth` | Subsonic token/legacy/API-key/basic auth, Argon2id, AES-GCM vault, JWT |
| `internal/scanner` | Walk, fast pass, tag/probe parse workers, single DB writer, prune |
| `internal/artwork` | Cover extraction (embedded → folder image), resize cache |
| `internal/api/opensubsonic` | Route table, envelope, handlers, params, Web UI API |
| `internal/lyrics` | LRC parsing and sidecar discovery |
| `internal/dsp` | cgo binding to the Rust crate (build-tagged) |
| `internal/analyzer` | Worker pool that turns decoded features into DB rows |

### 4.2 Request lifecycle

1. chi matches `/rest/{method}`.
2. `dispatch` normalises the method name (strips `.view`), looks it up in the
   route table, and rejects unknown methods with Subsonic error 70.
3. Every method except `getOpenSubsonicExtensions` is authenticated. The
   `Authenticator` tries, in order: API key, HTTP Basic, Subsonic token, legacy
   `p=`.
4. The handler receives a `*auth.Principal`, the parsed `params`, and writes
   through the envelope helpers. JSON is the default; `f=xml` switches encoder.
5. Errors are always Subsonic envelopes (`subsonic-response` with `status`,
   `version`, `error.code`, `error.message`), never bare HTTP errors.

### 4.3 Authentication

* **Subsonic token** — `t = md5(password + s)`. Verification needs the
  plaintext password, so users carry two secrets: an Argon2id hash for the Web
  UI and an AES-256-GCM sealed plaintext for Subsonic.
* **Legacy `p=`** — hex or plaintext password. Rejected over cleartext HTTP
  unless `SONCORE_ALLOW_INSECURE_LEGACY=true`.
* **API keys** — stored as SHA-256 hashes with a display prefix; accepted via
  `apiKey=`, `X-ND-Authorization`, or `Authorization: Bearer`.
* **Web UI** — Argon2id login, HS256 JWT in an HttpOnly cookie.
* `getOpenSubsonicExtensions` is intentionally unauthenticated per spec.

### 4.4 Response envelope

`envelope.go` and `types.go` define a custom `ExtensionList` marshaller and
omit empty optional arrays. This matters for clients that treat an empty
`<artists/>` element differently from its absence. XML and JSON share the same
structs; only the encoder differs.

### 4.5 Streaming and transcoding

`stream` behaviour is deliberately split:

* **No `format` parameter** → direct play. The original file is served with
  `http.ServeContent`, giving `Range`, `206 Partial Content`, `Accept-Ranges`,
  and `ETag` for free. This is the path Symfonium uses for gapless playback.
* **Explicit `format`** → ffmpeg transcode. The output is streamed as chunked
  `audio/mpeg` (or opus/aac) with `X-Accel-Buffering: no` so NGINX does not
  buffer. Bitrate is clamped per codec (`maxBitRate` is kbps).
* `-vn` is always passed: without it ffmpeg copies embedded cover art into the
  output container, inflating the stream far past the requested bitrate.

`getCoverArt` resolves an album/artist/track ID to a source image, resizes
through ffmpeg into the cache, and serves it with an immutable `ETag` because
cover art for a given ID never changes in place.

### 4.6 Scanner pipeline

```
walk ──▶ collect (path, mtime, size)
          │
          ├─ unchanged? (single indexed lookup) ──▶ skip
          │
          └─ changed/new
                │  bounded workers (NumCPU/2)
                ▼
          read tags + ffprobe
                │
                ▼
          single writer goroutine ──▶ SQLite transaction
                │
                ▼
          prune deleted tracks / orphan albums / artists
```

Why a single writer: SQLite in WAL mode allows many readers but only one
writer. Serialising writes in Go avoids `SQLITE_BUSY` storms and keeps scan
transactions short. The pool size is deliberately `NumCPU/2` so a scan never
saturates the box while someone is streaming.

Fast-pass identity is `(file_path, file_mtime, file_size)`. A full rescan of an
unchanged 1,931-file library costs ~56 ms.

### 4.7 Web UI API and mix engine

The first-party UI does not use Subsonic token auth (it has no password at
runtime); it uses the session cookie from `POST /api/login`.

```
POST /api/login ──▶ Auth.AuthenticateWeb (Argon2id) ──▶ HS256 JWT cookie
                                                          │
/api/* (except login/logout) ────────────────────────────┤ requireSession
                                                          ▼
                        library / mixes / vibe / stats handlers
```

* **Route order is load-bearing.** `/rest/*`, `/healthz` and `/api/*` are
  registered before the SPA fallback; otherwise `index.html` swallows API calls.
  A test asserts `/rest/ping` never returns HTML.
* **CSRF.** The cookie is `HttpOnly` + `SameSite=Strict`, and mutating requests
  must be `Content-Type: application/json` — a cross-site form cannot send that
  without a preflight, which the server never grants.
* **Static assets** are embedded (`go:embed`) and served from memory; hashed
  assets get a one-year immutable cache, HTML is `no-cache`.
* **Telemetry** is exposed here rather than through OpenSubsonic, because the
  protocol has no field for BPM/key/LUFS. `db.Track.Album.Artist` carry JSON tags
  for this surface.

**Mix generation** (`internal/mix`) is pure and deterministic:

```
candidates (tracks + features + vectors)
      │  filter BPM / energy
      ▼
MMR selection   argmax λ·relevance − (1−λ)·maxSimToPicked      λ = 1 − diversity
      │
      ▼
greedy ordering  min 0.45·keyCost + 0.35·tempoCost + 0.20·energyCost
      │
      ▼
steps with relevance, transition, keyRelation, bpmDelta
```

Relevance is cosine to the centroid of up to three tracks per seed artist; with
no seeds it falls back to a play-count prior. The candidate pool comes from two
queries (`TracksWithFeatures`, then the whole vector table), and the engine uses
the embedding space when the library has embeddings.

**Vibe prompt parsing** is a keyword/artist/BPM extractor, not a model (ADR-035).
It reports every rule it applied and flags prompts it could not interpret.

## 5. Rust compute plane

### 5.1 Why Rust at all

BPM/key/loudness analysis is CPU-bound DSP with tight loops and no I/O
concurrency. Rust gives predictable performance and memory safety without a
GC, and its ecosystem (symphonia, rustfft, ebur128) is mature. Keeping it in a
staticlib linked by cgo preserves the single-binary goal.

### 5.2 C ABI

The entire surface is three functions:

```c
struct SoncoreAnalysis *soncore_analyze_track(const char *path);
void soncore_free_analysis(struct SoncoreAnalysis *ptr);
const char *soncore_dsp_version(void);
```

`SoncoreAnalysis` is a flat `#[repr(C)]` struct. It carries an `ok` flag, an
optional `error` C string, and all scalar features. The header
`rust/soncore_dsp/include/soncore_dsp.h` is generated by cbindgen at build
time, so Go never hand-maintains struct offsets.

### 5.3 Ownership and safety rules

1. **One allocation crosses the boundary.** `soncore_analyze_track` boxes the
   result and returns a raw pointer. Go must call `soncore_free_analysis`
   exactly once, in a `defer`.
2. **Panics never escape.** The body runs inside `catch_unwind`; a panic is
   converted to `ok = 0` plus an error message. `panic = "unwind"` is required
   in the release profile for this to work.
3. **No global mutable state.** Every call owns its buffers. This makes
   concurrent calls from Go safe without locks.
4. **No async runtime.** No `tokio`, no threads spawned in Rust. Go decides
   parallelism.

### 5.4 Decode and analysis pipeline

```
file ──▶ symphonia decode ──┬──▶ EBU R128 loudness (LUFS)
                            ├──▶ peak / duration / rate / channels
                            └──▶ mono downmix ──▶ 11,025 Hz resample
                                                        │
                                                        ▼
                                              one STFT pass (1024/256)
                                                        │
                        ┌───────────────────────────────┼───────────────────────┐
                        ▼                               ▼                       ▼
                spectral flux                   chroma vector            spectral shape
                        │                               │                       │
                 autocorrelation                 Krumhansl-Schmuckler     centroid/rolloff/
                        │                               │                 band ratios/ZCR/DR
                        ▼                               ▼                       ▼
                    BPM + confidence            key + Camelot + conf    energy/brightness/
                                                                        acousticness/vocal
```

Bounds and choices:

* Mono at **11,025 Hz** — enough for tempo, harmony, and timbre; keeps FFTs
  small.
* Hard cap of **600 s** per track — long sets still get features and memory
  stays O(1) per call.
* The resampler is **streaming linear interpolation**; it retains only the
  samples needed for the next output step, never the whole track.
* Loudness is measured on the original rate (downmixed to ≤2 channels) because
  EBU R128 is rate-sensitive.
* Camelot mapping lives in Rust (`key_index` + `key_is_minor` in, `"8A"` out)
  so every consumer sees the same wheel.

### 5.5 Build integration

* `Cargo.toml` uses `crate-type = ["staticlib", "rlib"]`. `staticlib` is what
  Go links; `rlib` keeps `cargo test` working.
* `build.rs` runs cbindgen and writes `include/soncore_dsp.h`.
* Go's `internal/dsp` has two files:
  * `dsp_cgo.go` (`//go:build soncore_dsp`) — cgo, LDFLAGS pointing at
    `rust/soncore_dsp/target/release`, calls the C ABI.
  * `dsp_stub.go` (`//go:build !soncore_dsp`) — returns "unavailable" so plain
    `go build ./...` and `go test ./...` work without Rust installed.
* `make build` will pass `-tags soncore_dsp` once the binding is wired; until
  then the default build is pure Go.

### 5.6 Analysis scheduling

The analyzer is a Go worker pool, not a Rust thread pool:

```
scanner OnIndexed(trackID, path)
        │  non-blocking enqueue (dropped if the queue is full)
        ▼
   analyzer queue ──▶ N workers ──▶ dsp.Analyze(path) ──▶ UpsertAudioFeatures
        ▲
        │  backfill: rows with no feature row, 256 at a time
   startup / manual trigger
```

* Workers default to **1** (`SONCORE_ANALYZE_WORKERS`) so analysis never
  competes with streaming on an N150.
* Enqueue is deliberately lossy. A dropped job is not lost: the track has no
  feature row, so the next backfill picks it up. A scan therefore never blocks
  on analysis.
* Backfill runs at boot (`SONCORE_ANALYZE_ON_START`), after every scan, and on
  a two-minute ticker; it walks `tracks LEFT JOIN track_audio_features` in
  batches. The ticker is what recovers jobs the lossy queue dropped without a
  process restart.
* Two failure classes are distinguished:
  * **Permanent input problems** (unsupported format such as Opus, a
    non-UTF-8 path, or a file that decodes to no audio) are recorded as
    `analyzer = 'unsupported…'`. The row exists, so the track leaves the
    backlog and is never retried forever.
  * **Transient failure** (I/O, malformed file) writes nothing and is retried
    by a later backfill.
* Staleness is handled in SQL: `trg_tracks_features_stale` deletes the feature
  row whenever `tracks.file_mtime` changes, so a re-indexed file is
  automatically re-analyzed even if its enqueue was dropped.

### 5.7 Lyrics waterfall

```
embedded LYRICS tag ──▶ .lrc sidecar ──▶ cached row ──▶ LRCLIB ──▶ NetEase ──▶ QQ
      (local, authoritative)                            (network, best effort)
```

* Local sources win: they are cheap and authoritative, and never touch the
  network.
* The first successful network result is persisted in `track_lyrics` as
  `structured_json` + `plain_text`; later requests are served from SQLite.
* A total miss writes a row with `source = 'negative'` and
  `negative_until = now + 14d`, so providers are not hammered on every play.
* Lookups are single-flighted per track: concurrent requests share one
  in-flight provider walk.
* Each provider gets a 6 s budget and the chain is configurable
  (`SONCORE_LYRICS_PROVIDERS`), including `none` for fully offline use.
* Plain (unsynced) lyrics are expanded into untimed lines before being stored
  or returned, because OpenSubsonic clients render `synced=false` documents
  line by line and an empty `line` array shows nothing.
* Decorated titles ("Song (Remix)", "Song - Remastered", "Song feat. X") are
  retried with a cleaned variant, which is required for real libraries.

### 5.8 Sonic similarity

```
track_audio_features ──▶ internal/similar.Vector() ──▶ track_vectors (vec0)
                                                              │
                          getSonicSimilarTracks  ◀────────────┤ kNN
                          findSonicPath          ◀────────────┤ greedy walk
                          getSimilarSongs2       ◀────────────┘
```

* **Storage.** `sqlite-vec` is compiled into the binary via
  `asg017/sqlite-vec-go-bindings` and registered at driver init, so every
  connection can answer `embedding MATCH ? AND k = ?`. Two `vec0` tables exist:
  `track_vectors` (22-d acoustic) and `track_vectors_embed` (512-d CLAP).
  Both use TEXT primary keys.
* **Acoustic vector.** A 22-dim unit vector: tempo, energy, brightness,
  acousticness, vocal presence, loudness, dynamic range, centroid, rolloff,
  ZCR, key (cos/sin), mode, peak, and 8 octave-band shares. Weights bias each
  dimension; L2 normalisation makes sqlite-vec's distance monotone with cosine
  similarity.
* **Embedding vector.** 512-d CLAP audio tower output, mean-pooled over three
  10 s windows (30 s, 75 s, 120 s) and L2-normalised.
* **Why the projection is in Go.** The acoustic projection is a fixed formula
  over 22 numbers, run once per analysis. Keeping it in Go means the recipe can
  change without rebuilding the staticlib. Signal extraction and inference stay
  in Rust.
* **Deletion.** vec0 has no foreign keys, so triggers on `tracks` and
  `track_audio_features` delete the matching rows. vec0 also does not implement
  UPSERT, so writes are DELETE+INSERT in one immediate transaction.
* **Versioning.** `track_audio_features.analyzer_version` is compared against
  `db.AnalyzerVersion` at boot; older rows are deleted, which (via the trigger)
  deletes their vectors, and the normal backfill recomputes both. Embeddings
  carry their model name; rows from a different model are deleted so two
  incompatible spaces never coexist.
* **Endpoint semantics.**
  * `getSonicSimilarTracks` returns `count` neighbours, never the seed, with
    `similarity = 1 - d²/2` remapped to 0..1.
  * `getSimilarSongs2` uses the same ranking and degrades to album/artist
    neighbours when a track has no vector (unanalyzed library).
  * `findSonicPath` precomputes the target's 256-nearest neighbourhood as a
    "closer to the end" map, then greedy-steps through each node's neighbours.
    It always emits the start first and the end last; when the walk cannot
    improve, it jumps directly and reports the real transition similarity.
  * Both endpoints pick one space per request: embeddings when both endpoints
    have them, acoustic otherwise.

### 5.9 Embedding pipeline

Rust, behind the `embed` cargo feature:

```
decode 10 s @ 48 kHz mono (streaming, 3 windows)
  -> repeat-pad / reflect-pad, periodic Hann, FFT 1024, hop 480
  -> |X|^2 (513 bins) x 64 Slaney mel filters (50 Hz .. 14 kHz)
  -> 10*log10(max(x, 1e-10))            (power_to_db, reference 1.0)
  -> ONNX audio tower [1, 1, 1001, 64] -> 512-d -> L2 normalise
  -> mean over windows -> L2 normalise
```

Design notes:

* **The STFT is f64.** With f32 the roundoff floor sits around -53 dB relative
  to the peak, which is *above* the true energy of the top mel bands for typical
  music — eight of the 64 bands would be dominated by arithmetic noise. The
  reference implementation computes in float64.
* **No mean/std standardisation.** HuggingFace's `rand_trunc` path does not
  apply any; adding it silently produces plausible but wrong vectors.
* **Three fixed windows**, not random crops: re-analysing a track must produce
  the same embedding, and `rand_trunc` would make that impossible.
* **ONNX Runtime is statically linked** by `ort` (`download-binaries`), so the
  binary stays a single file with no runtime `.so`. This is why the cgo link
  flags gained `-lstdc++`.
* **The model is not bundled.** `SONCORE_EMBED_MODEL` points at a CLAP
  audio-tower ONNX file; without it the server silently stays on acoustic
  vectors.
* **Sessions are not concurrent.** `Session::run` takes `&mut self`, and the Go
  analyzer serialises inference with a mutex rather than duplicating a ~200 MB
  model per worker.

* **Known ceiling of the acoustic space.** Hand-crafted descriptors cannot
  separate two equally loud, equally bright tracks from different genres, so
  similarity scores cluster high. That is exactly what embeddings fixed: a
  same-album rock pair scores 0.95 while a cross-genre pair scores 0.84. The
  acoustic space stays as the always-available fallback (no model, no download,
  unsupported containers).

## 6. Data model

All timestamps are Unix seconds (UTC). IDs are deterministic UUIDv5 strings
derived from stable keys, so a rescan never churns client-side caches.

| Table | Purpose |
|---|---|
| `users` | Argon2id hash + AES-GCM sealed Subsonic password |
| `api_keys` | SHA-256 key hashes, scopes, last-used |
| `music_folders` | Library roots |
| `artists`, `albums`, `tracks` | Library catalogue |
| `track_audio_features` | BPM, Camelot key, LUFS, timbre, band shares, confidences (M2/M3) |
| `track_vectors` | `vec0` kNN index over the acoustic vector (M3) |
| `track_vectors_embed` | `vec0` kNN index over the 512-d CLAP embedding (M3) |
| `track_embeddings` | Embedding metadata: model name, dimension, updated_at |
| `track_lyrics` | Waterfall results + negative cache |
| `playback_events` | Scrobbles and completion/skip telemetry |
| `smart_mixes` | Saved vibe definitions |
| `playlists`, `playlist_items` | Static and dynamic playlists |
| `play_queue` | Per-user queue positions |
| `play_queue_meta` | Cursor (`current_index`, `position_ms`) — migration 0002 |
| `now_playing` | Live session table |
| `scan_state` | Single-row scan status |
| `schema_migrations` | Applied migration filenames |

Migrations are embedded with `go:embed`, applied in filename order, each in its
own transaction, and recorded exactly once. New schema changes always add a new
numbered file; existing files are immutable.

Current migrations:

| File | Purpose |
|---|---|
| `0001_init.sql` | Core catalogue, auth, telemetry, queues, scan state |
| `0002_play_queue_meta.sql` | Queue cursor (`current_index`, `position_ms`) |
| `0003_audio_feature_details.sql` | Confidences, key index/mode, raw spectral values |
| `0004_features_staleness_trigger.sql` | Delete features when a file's mtime changes |
| `0005_track_vectors.sql` | `vec0` kNN table + delete triggers |
| `0006_timbre_bands.sql` | Band shares, analysis versioning, 22-dim vector index |
| `0007_track_embeddings.sql` | 512-d CLAP vector index, model column |

## 7. Concurrency and performance

| Path | Model | Budget |
|---|---|---|
| HTTP requests | One goroutine each, no write timeout | — |
| Audio streaming | Direct file serve / ffmpeg pipe | Long-lived by design |
| Scan parse | `NumCPU/2` workers → one writer | ~41 s for 1,931 files |
| Rescan (unchanged) | Indexed lookup per file | ~56 ms |
| Analysis (M2) | 1–2 workers, low priority | Background only |
| SQLite reads | Pool of `max(4, NumCPU)` | WAL, concurrent |
| SQLite writes | `_txlock=immediate`, serialised | Short transactions |

`http.Server` intentionally has **no `WriteTimeout`**: a track can stream for
an hour. `ReadHeaderTimeout` and `IdleTimeout` still bound slowloris-style
abuse.

## 8. Failure handling

* **Malformed audio** — Rust returns `ok = 0` with an error; Go logs and marks
  the track unanalysed. The track still indexes and streams if ffmpeg can read
  it.
* **ffprobe failure** — tags alone are enough to index; duration may be 0.
* **ffmpeg failure** — the transcode request fails; direct play still works.
* **Scan failure** — recorded in `scan_state.error`; previous data is kept.
* **Database busy** — 10 s busy timeout plus serialised writes.
* **Panic in a handler** — chi `Recoverer` returns 500 and the process lives.
* **Panic in Rust** — caught at the FFI boundary, converted to an error result.

## 9. Security model

* Process bound to loopback; TLS terminated at NGINX.
* Two password representations: Argon2id (Web UI) and AES-256-GCM sealed
  plaintext (Subsonic token verification). The master key comes from
  `SONCORE_SECRET_KEY` or `data/secret.key` (mode `0600`).
* API keys are stored only as SHA-256 hashes.
* Legacy `p=` is HTTPS-gated by default.
* systemd unit uses `ProtectSystem=strict`, `NoNewPrivileges`,
  `PrivateTmp`, read-only library, and a single writable data directory.
* `internal/auth.Authenticator` is the one place to add scoped device keys,
  OIDC/forward-auth, and rate limiting.

## 10. Extensibility seams

| Future feature | Seam |
|---|---|
| Scoped device keys | `Authenticator.Authenticate` + `api_keys.scopes` |
| OIDC / Authelia | New method inside `Authenticator` |
| New Subsonic endpoint | Add a method to `Handler.routes` |
| New schema | New numbered migration |
| New DSP feature | New field in `SoncoreAnalysis` + cbindgen regen |
| Embeddings | `embedder.rs` + `track_embeddings` + `sqlite-vec` |
| Vibe engine | `smart_mixes` + analysis columns |
| Web UI | `/api/webui/*` handlers, JWT middleware |

---

## 11. Analysis and discovery

### Audio analysis

With the Rust compute plane linked (`make build-dsp`), every indexed track is
analyzed in the background:

| Feature | Method |
|---|---|
| Tempo | spectral-flux onset envelope → zero-padded tempogram (no octave folding) |
| Key | chroma + Krumhansl-Schmuckler, plus Camelot code |
| Loudness | EBU R128 integrated (LUFS) |
| Dynamic range | p95 − p10 frame RMS |
| Timbre | centroid, 85 % rolloff, zero-crossing rate, 8 octave-band shares |
| Mood proxies | energy, brightness, acousticness, vocal presence |

Mono, 11,025 Hz, 600 s cap, one or two workers. Unsupported containers (e.g.
Opus) are recorded as `unsupported:<ext>` instead of being retried forever.

### Recommendation playlists

| Playlist | Basis |
|---|---|
| `For You · <anchor>` ×2–6 | k-means over the neighbourhood of the tracks you played; named after a dominant seed artist, genre, tag pair, or tempo/energy shape; ordered by harmonic/tempo transitions and an energy arc |
| `On Repeat` | started ≥ 3 times in the last 30 days |
| `Fresh Finds` | never played, nearest to what you finish |
| `Rediscover` | finished (or repeatedly played) but not heard in 30 days |

Every generated playlist has a composed cover, a one-line reason in its comment,
`readonly` and `validUntil`. The cluster count scales with the evidence (2–6,
never a fixed three), and there are no library-wide genre or preset shelves:
those were identical for every account. They are real Subsonic playlists with
ids that persist across regeneration and temporary disappearance, so clients
update instead of importing a new copy. Clusters regenerate daily;
Fresh/Rediscover/On Repeat every six hours, and early once five new distinct
tracks (or ten plays) arrive.

Clusters are built from plays, not library density: a new genre claims its own
mix. Sessions feed a personal co-listening graph. The anchor name is frozen for
the life of the slot (ADR-057), so a content shift does not look like a new
playlist in name-keyed clients; the reason names the artists actually in the
playlist.

### Acoustic map

`GET /api/explore` projects every analysed track into two dimensions with two
power iterations over the active space (CLAP embeddings when present, the
22-d acoustic vectors otherwise). The projection is deterministic — fixed
start vector, fixed iteration count, canonical sign, tracks sorted by id — so
the map does not move between page loads or restarts. Centring then deflating
the first component keeps the axes orthogonal. Each axis is scaled by its
2nd–98th percentile (outliers clamp to the border) so the dense core gets the
canvas, and the response reports the variance explained by PC1/PC2 plus the
analysed feature each axis correlates with most strongly.

Clusters are computed by deterministic k-means on the **full** vectors, not the
2D shadow; their labels come from the most common genre (with a second genre or
artist when two regions would otherwise share a name). The UI draws low zoom as
alpha-accumulated points with a label and colour dot for every cluster and hull
outlines on the largest few, and high zoom as individual points with track
labels. Neighbours are requested for the map's
own space (an acoustic map must not paint CLAP neighbours on it) and drawn as
seed→neighbour lines. The map also has a text filter, a full list fallback,
fit/focus controls, and keyboard pan/zoom/select. The result is cached for
15 minutes per space (`?refresh=1` bypasses it).

### Similarity

Two spaces are indexed by `sqlite-vec`:

| Space | Vector | When |
|---|---|---|
| Embeddings | 512-d CLAP audio tower | model configured and track embedded |
| Acoustic | 22-d hand-crafted descriptors | always, fallback |

Endpoints prefer embeddings and degrade per track. CLAP uses three 10-second
windows (30 s, 75 s, 120 s), L2-normalises each, averages and normalises;
roughly 1.2 s/track on an N150. Measured separation: same album 0.95,
cross-genre 0.84. Swapping the embedding model drops incompatible vectors;
adding a descriptor bumps `db.AnalyzerVersion` and invalidates old rows.
