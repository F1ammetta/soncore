# Soncore — the complete project

> One document, everything: what Soncore is, how it is built, how it behaves,
> what exists today, what is half-finished, what is broken by design, and what
> comes next. If you read only one file, read this one. The other documents
> (`README.md`, `docs/ARCHITECTURE.md`, `docs/DECISIONS.md`,
> `docs/DEVELOPMENT.md`, `docs/WEBUI.md`, `docs/BACKLOG.md`, `AGENTS.md`) remain
> authoritative for their specific area, but this is the coherent whole.

---

## 1. What Soncore is

Soncore is a **single-binary, self-hosted OpenSubsonic music server**. One
process, one SQLite database, one static binary that also contains a Rust
compute plane for audio analysis and a compiled web UI.

It exists to be a better *discovery* server than Navidrome while remaining
completely compatible with existing clients — primarily **Symfonium** on
Android. "Discovery" means: know what a track sounds like (tempo, key,
loudness, timbre, learned embeddings), know how *you* listen (completions,
skips, repeats, recency), and turn both into things you can actually play:
similar-track radio, harmonic mixing, self-updating playlists, and synced
lyrics.

### The name collision, once and for all

| Name | What it is | Where |
|---|---|---|
| **Symfonium** | Android Subsonic/OpenSubsonic client by Tolriq | the user's phone |
| **Symphonia** | pure-Rust audio demuxer/decoder crate | `rust/soncore_dsp` |
| **Soncore** | this server | here |

Symfonium and Symphonia are unrelated. The similarity is accidental.

### Goals

1. **One binary.** No sidecars, no message queue, no model server, no Node at
   runtime. `soncore` + SQLite + two ONNX files is the whole system.
2. **Client compatibility first.** Every endpoint Symfonium needs must behave
   exactly as the protocol says, in JSON and XML, with protocol-shaped errors.
3. **Better discovery than Navidrome.** Acoustic features, embeddings,
   similarity, harmonic transitions, lyrics, behaviour-aware playlists.
4. **Runs on a low-power box.** Target: Intel N150, 4 cores, no GPU. Analysis
   and inference are background work with hard memory bounds and must never
   starve streaming.
5. **Boring internals.** Synchronous code, explicit ownership, deterministic
   IDs, append-only migrations, no hidden background magic beyond a handful of
   documented tickers.
6. **Explainable.** Every automatic decision (prompt interpretation, mix order,
   recommendation naming) reports what it did, or can be inspected.

### Non-goals

* Transcoding quality leadership — ffmpeg does that.
* Multi-tenant hosting or horizontal scale-out. One library, one database.
* A tag editor or media manager.
* Async Rust. Ever.
* Third-party telemetry, external LLMs by default, or sending library data off
  the box.

### The shape of the thing

```
Go           ~16,200 lines   control plane, HTTP, SQL, scanning, orchestration
Rust          ~2,100 lines   DSP + CLAP inference behind a C ABI
Svelte/TS     ~2,600 lines   web UI, compiled to ~44 kB gzipped and embedded
```

---

## 2. Status at a glance

| Milestone | Scope | State |
|---|---|---|
| **M1** | Go control plane: config, schema, auth, scanner, streaming, OpenSubsonic | ✅ complete, verified on the real library |
| **M2** | Rust DSP via cgo (BPM, key, LUFS, timbre) + lyrics waterfall | ✅ complete, verified |
| **M3** | `sqlite-vec`, acoustic vectors, CLAP embeddings, similarity endpoints | ✅ complete; MERT deferred |
| **M4** | Mix engine, session API, embedded Svelte UI, playlists, recommendations | ✅ Complete: acoustic map shipped; polish ongoing |

**Live instance:** `https://test.soncore.net` (behind Cloudflare), Soncore bound
to `127.0.0.1:4534`, data in `/var/lib/soncore`, library `/srv/music`, running
beside Navidrome on the same machine (Navidrome owns `:4533` and
`music.soncore.net`).

**Library today:** 1,931 audio files, ~990 albums, ~768 artists, 88 genres.
1,930 analysed (one Opus file is correctly recorded as unsupported), 1,927 with
CLAP embeddings.

---

## 3. Architectural principles

These are the rules that explain almost every odd decision in the code.

1. **Go owns concurrency.** Rust functions are synchronous, blocking, and spawn
   nothing. Parallelism comes from Go running several calls at once.
2. **One allocation crosses the FFI boundary.** `soncore_analyze_track` returns
   a pointer; Go frees it with `soncore_free_analysis` in a `defer`. The
   embedder is an opaque handle owned by Go.
3. **Panics never escape Rust.** Every exported function runs inside
   `catch_unwind`; `panic = "unwind"` is mandatory in the release profile.
4. **No global mutable state in Rust.** One process-wide ONNX session lives
   behind a Go mutex, not a `static`.
5. **Every automatic feature degrades.** No model? Acoustic vectors. No
   embeddings? Prompt falls back to metadata matching. No lyrics provider?
   Sidecars. A failure never blocks startup or playback.
6. **Numbers order; they do not decide.** Tempo/key/loudness shape transitions
   and ranking, but a prompt never becomes `bpm >= N`, and a low-confidence
   estimate never gates inclusion.
7. **Bounded work.** Analysis: mono, 11,025 Hz, 600 s cap. Embeddings: three
   10 s windows. Scans: bounded workers. Every queue can drop work safely
   because a backfill re-discovers it.
8. **Append-only migrations.** Schema changes are new numbered files; applied
   migrations are never edited.
9. **Protocol errors are envelopes.** `/rest/*` never returns a bare HTTP error
   body; it returns `subsonic-response` with `status="failed"` and a code.
10. **Determinism where clients cache.** UUIDv5 IDs, stable playlist ids across
    refreshes, deterministic mixes (ties break on track id).

---

## 4. System topology

```
                    ┌──────────────────────────────┐
   Symfonium /      │ NGINX                        │
   Feishin / browser│ TLS · proxy_buffering off    │
                    └───────────────┬──────────────┘
                                    │ 127.0.0.1:4534
                    ┌───────────────▼──────────────────────────────┐
                    │ soncore (one process)                        │
                    │                                              │
                    │  ┌────────────────────────────────────────┐  │
                    │  │ Go control plane                       │  │
                    │  │ chi · database/sql · goroutines        │  │
                    │  │ scanner · auth · streaming · analyzer  │  │
                    │  │ mix engine · recommendations · web UI  │  │
                    │  └───────────────┬────────────────────────┘  │
                    │                  │ cgo (static archive)      │
                    │  ┌───────────────▼────────────────────────┐  │
                    │  │ Rust compute plane                     │  │
                    │  │ symphonia · rustfft · ebur128 · ort    │  │
                    │  │ decode · tempo · key · LUFS · CLAP     │  │
                    │  └────────────────────────────────────────┘  │
                    └──────────────────────┬───────────────────────┘
                                           │
                      ┌────────────────────▼─────────────────────┐
                      │ SQLite (WAL) + sqlite-vec                 │
                      │ /var/lib/soncore/soncore.db               │
                      │ models, cover cache                       │
                      └──────────────────────────────────────────┘
```

There is no IPC and no RPC. The Rust archive is linked into the Go binary;
ONNX Runtime is linked into the Rust archive. At runtime the process is a single
executable plus its data directory.

---

## 5. Ownership model

| Concern | Owner | Notes |
|---|---|---|
| HTTP server, routing, auth, JSON/XML | Go | chi, stdlib |
| Goroutines, cancellation, timeouts | Go | no write timeout for streams |
| SQLite pool, transactions, migrations | Go | one writer, many readers |
| Filesystem walking, tags, ffprobe | Go | bounded workers |
| ffmpeg/ffprobe subprocesses | Go | PATH inherited from systemd |
| Audio decode, FFT, tempo, key, LUFS | Rust | synchronous, bounded |
| Mel + CLAP audio text/audio inference | Rust | optional `embed` feature |
| Vector storage and kNN | SQLite (`vec0`) | in-process extension |
| Mix selection/ordering, retrieval, recs | Go | pure and testable |
| UI rendering, audio element, media session | Browser | Svelte 5 |

### Why Rust at all

Decoding and spectral analysis are tight CPU loops; Rust gives predictable
performance without a GC, and `symphonia`/`rustfft`/`ebur128` are solid. The
single-binary requirement makes a linked staticlib the natural packaging.

### Why not Leptos/WASM for the UI

Leptos's main advantage is end-to-end Rust type sharing with an Axum backend.
Soncore has a Go backend and a JSON protocol, so that advantage does not exist.
The cost — 30–90 s rebuilds, `web-sys` friction around audio/canvas — is real.
Svelte 5 + Tailwind compiles to static assets embedded with `go:embed`.

---

## 6. Repository map

```
cmd/soncore/main.go          wiring, bootstrap, graceful shutdown
internal/
  config/                    env parsing, secret-key resolution
  db/                        connection, migrations, every SQL query
    migrations/              0001…0010, append-only
  auth/                      token/legacy/API-key/basic, Argon2id, AES-GCM, JWT
  scanner/                   walk, fast pass, tag/probe workers, single writer
  artwork/                   cover extraction + ffmpeg resize cache
  api/opensubsonic/          route table, envelope, handlers, session API
  dsp/                       cgo binding (build-tagged) + stub + no-cgo variant
  analyzer/                  analysis/embedding worker pool, backfills
  similar/                   22-d acoustic vector projection
  mix/                       MMR selection + harmonic/tempo ordering
  vibe/                      hybrid prompt retrieval
  recommend/                 k-means clusters, rediscover, fresh
  lyrics/                    waterfall, LRC parsing, LRCLIB/NetEase/QQ
  webui/                     embedded dist + SPA fallback
rust/soncore_dsp/
  src/lib.rs                 FFI surface, panic containment, Camelot
  src/decoder.rs             symphonia decode, LUFS, streaming resampler
  src/dsp.rs                 tempogram tempo, chroma key, timbre
  src/embed.rs               mel spectrogram + CLAP audio/text inference
  tests/embed_real.rs        env-gated real-model check
  include/                   generated C header (cbindgen)
web/                         Svelte 5 source (routes, components, stores)
deploy/                      systemd unit, env example, NGINX config
docs/                        architecture, ADRs, development, UI design, backlog
PROJECT.md                   this document
```

---

## 7. Configuration

Everything is environment-driven; there is no config file. Defaults assume a
loopback bind behind a proxy.

| Variable | Default | Meaning |
|---|---|---|
| `SONCORE_BIND_ADDR` | `127.0.0.1:4533` | listen address |
| `SONCORE_MUSIC_DIR` | `/srv/music` | library root (read-only) |
| `SONCORE_DATA_DIR` | `./data` | DB, secret key, caches, models |
| `SONCORE_SECRET_KEY` | auto | 32-byte key; hex/base64/raw; else `data/secret.key` 0600 |
| `SONCORE_TRUST_PROXY` | `false` | honour `X-Forwarded-*` |
| `SONCORE_DEFAULT_FORMAT` | `json` | `f` fallback (`json`/`xml`) |
| `SONCORE_SCAN_ON_START` | `true` | initial scan |
| `SONCORE_SCAN_INTERVAL` | `6h` | periodic rescan (`0` disables) |
| `SONCORE_SCAN_WORKERS` | `NumCPU/2` | tag/probe concurrency |
| `SONCORE_ANALYZE_ON_START` | `true` | analysis backfill at boot |
| `SONCORE_ANALYZE_WORKERS` | `1` | DSP pool size |
| `SONCORE_EMBED_MODEL` | — | CLAP **audio** tower ONNX |
| `SONCORE_EMBED_TEXT_MODEL` | — | CLAP **text** tower ONNX |
| `SONCORE_EMBED_TOKENIZER` | — | HuggingFace `tokenizer.json` |
| `SONCORE_LYRICS_PROVIDERS` | `lrclib,netease,qq` | order; `none` = local only |
| `SONCORE_LYRICS_TIMEOUT` | `8s` | per-provider budget |
| `SONCORE_LYRICS_NEGATIVE_TTL` | `336h` | negative-cache lifetime |
| `SONCORE_FFMPEG` / `SONCORE_FFPROBE` | `ffmpeg` / `ffprobe` | tool paths |
| `SONCORE_ADMIN_USER` | `admin` | bootstrap only |
| `SONCORE_ADMIN_PASSWORD` | generated | bootstrap only |
| `SONCORE_ALLOW_INSECURE_LEGACY` | `false` | allow `p=` over HTTP |
| `SONCORE_LOG_LEVEL` | `info` | `debug`…`error` |
| `SONCORE_SESSION_TTL` | `720h` | web session lifetime |

`$SONCORE_DATA_DIR` contains `soncore.db` (+ WAL), `secret.key`, `cache/artwork/`
and optionally `models/`.

---

## 8. Data model

SQLite in WAL mode, `foreign_keys=on`, `busy_timeout=10s`,
`_txlock=immediate`; a single logical writer (the scanner and analyzer batches),
many readers.

IDs are deterministic UUIDv5 from stable keys: relative file path for tracks,
artist name for artists, `(album artist, album)` for albums. A rescan therefore
never churns client caches. User objects (users, API keys, mixes, playlists)
use random UUIDs.

All timestamps are Unix seconds UTC.

| Table | Purpose |
|---|---|
| `users` | Argon2id hash + AES-256-GCM sealed plaintext (for Subsonic token auth) |
| `api_keys` | SHA-256 hashes, prefix, scopes, last use |
| `music_folders` | library roots |
| `artists`, `albums`, `tracks` | catalogue; `tracks` carries file identity and counters |
| `track_audio_features` | BPM, key, LUFS, timbre, bands, `analyzer_version` |
| `track_vectors` | `vec0` index, 22-d acoustic vector |
| `track_vectors_embed` | `vec0` index, 512-d CLAP embedding |
| `track_embeddings` | embedding metadata: model name, dim, updated_at |
| `track_lyrics` | waterfall result + negative cache |
| `playback_events` | one row per play: played_ms, completion, skipped, `counted` |
| `smart_mixes` | saved mix definitions (prompt, seeds, ranges, diversity) |
| `recommendation_playlists` | generated playlist rows (kind, key, playlist id) |
| `playlists`, `playlist_items` | real Subsonic playlists; `is_dynamic`, `smart_mix_id` |
| `play_queue` + `play_queue_meta` | per-user queue and cursor |
| `now_playing` | live sessions |
| `scan_state` | single row |
| `schema_migrations` | applied migration filenames |

### Migrations

| File | Purpose |
|---|---|
| `0001_init.sql` | core schema |
| `0002_play_queue_meta.sql` | queue cursor |
| `0003_audio_feature_details.sql` | confidences, key index/mode, raw spectral values |
| `0004_features_staleness_trigger.sql` | mtime change → drop features |
| `0005_track_vectors.sql` | first `vec0` table + delete triggers |
| `0006_timbre_bands.sql` | band shares, `analyzer_version`, 22-d index |
| `0007_track_embeddings.sql` | 512-d CLAP index + model metadata |
| `0008_embedding_staleness.sql` | mtime change → drop embeddings |
| `0009_playback_counted.sql` | idempotent play counting |
| `0010_recommendations.sql` | generated recommendation rows |

Migrations are embedded with `go:embed`, applied in filename order, each in its
own transaction, recorded once. They are append-only.

### `vec0` realities

`sqlite-vec` is compiled in and registered at driver init. Two limitations shape
the code:

* **No UPSERT.** Every vector write is `DELETE` + `INSERT` in one transaction.
* **No foreign keys.** Deletion is enforced by triggers on `tracks`,
  `track_audio_features`, and `file_mtime` updates.
* The vector width lives in three places: `db.VectorDim`, `similar.Dim`, and the
  migration. Changing it means recreating the table (it cannot be altered).
* The `sqlite3` CLI cannot open the database (no `vec0` module). Inspect through
  the API or a Go program.

---

## 9. Request lifecycle

```
/rest/{method} → dispatch
   ├─ normalise name (strip .view), look up route table, else error 70
   ├─ authenticate (order below) unless getOpenSubsonicExtensions
   ├─ parse params → handler → envelope → JSON or XML
   └─ always HTTP 200 with a Subsonic envelope for protocol calls
```

**Auth order:** API key (query/`X-ND-Authorization`/Bearer) → HTTP Basic →
Subsonic token (`u`,`s`,`t`) → legacy `p=`. If **no** Subsonic credentials were
supplied and authentication fails with “no credentials”, the Web UI session
cookie is tried (ADR-036). If credentials *were* supplied and rejected, the
cookie is never used — a fallback that masked bad auth would confuse real
clients.

`getOpenSubsonicExtensions` is intentionally unauthenticated, per spec.

**Envelope rules:** JSON by default, `f=xml` fully supported from the same
structs; empty optional arrays are omitted rather than emitted as `<foo/>`;
errors carry `code`/`message`; `bitRate` is kilobits, `duration` is seconds in
the API and milliseconds in the DB.

---

## 10. Security model

* Process bound to loopback; TLS terminated at NGINX.
* Two password representations: **Argon2id** for web login and an
  **AES-256-GCM** sealed plaintext for Subsonic token verification (md5 needs
  the plaintext). The key is `SONCORE_SECRET_KEY` or `data/secret.key` (0600).
* API keys stored as SHA-256 hashes only.
* Web sessions are HS256 JWTs in an `HttpOnly`, `SameSite=Strict` cookie; the
  cookie is `Secure` when the request is HTTPS (honours `X-Forwarded-Proto`).
* Mutating `/api/*` calls must send `Content-Type: application/json`; a
  cross-site form cannot do that without a preflight the server never grants.
* Legacy `p=` is plaintext by design and HTTPS-gated unless explicitly allowed.
* systemd hardening: `ProtectSystem=strict`, `ProtectHome=read-only`,
  `NoNewPrivileges`, `PrivateTmp`, `PrivateDevices`, a single writable path.
* No third-party telemetry, ever.

Known gap: there is no password-change endpoint yet; rotating the admin
password requires a DB update.

---

## 11. Library scanning

```
walk root (skip @eaDir, .git, recyclers…)
  → collect (path, mtime, size)
  → fast pass: SELECT id, mtime, size by path
       unchanged → skip (no tag read, no ffprobe)
  → changed/new: bounded workers (NumCPU/2)
       dhowden/tag for metadata, ffprobe for technical data
  → single writer goroutine: artists/albums/tracks upserts in transactions
  → prune tracks whose files vanished, then orphan albums/artists
```

Deliberate choices:

* **Single writer** avoids `SQLITE_BUSY` storms and keeps scan transactions
  short; readers (streaming, API) never block for long.
* **Workers are `NumCPU/2`** so a scan never saturates the box while someone is
  streaming.
* Tags are optional: a file with no tags still indexes (filename fallback,
  duration from bitrate/size if ffprobe fails).
* Covers are extracted lazily on first request, not during the scan.

Measured: 1,931 files in **~41 s** cold, **~56 ms** warm.

---

## 12. Streaming and transcoding

Two distinct paths:

* **No `format` parameter → direct play.** The original file is served with
  `http.ServeContent`, giving `Range`, `206`, `Accept-Ranges` and `ETag` for
  free. This is what Symfonium uses for gapless playback and seeking.
* **Explicit `format` → ffmpeg.** Output is chunked `audio/mpeg` (or opus/aac)
  with `X-Accel-Buffering: no`. Bitrate is clamped per codec (`maxBitRate` is
  kbps: mp3 192/320, opus 128/256, aac 192/320).

**`-vn` is always passed.** Without it ffmpeg copies embedded cover art into the
MP3 ID3 tag: a 194 s track became 7.8 MB / 177 kbps instead of 3.12 MB / 128
kbps. Verified fix.

`getCoverArt` resolves album/artist/track → best embedded image or
`cover/folder/front/album.*`, resizes through ffmpeg into the cache, and serves
with an immutable `ETag` (cover art for an id never changes in place).

`http.Server` intentionally has **no `WriteTimeout`** (streams are long-lived);
`ReadHeaderTimeout` and `IdleTimeout` still bound slowloris abuse.

---

## 13. OpenSubsonic surface

Implemented methods:

* **System:** `ping`, `getLicense`, `tokenInfo`, `getOpenSubsonicExtensions`,
  `getMusicFolders`, `getScanStatus`, `startScan`
* **Browsing:** `getIndexes`, `getMusicDirectory`, `getArtists`, `getArtist`,
  `getAlbum`, `getSong`, `getGenres`, `getAlbumList`, `getAlbumList2`,
  `search2`, `search3`
* **Media:** `stream`, `download`, `getCoverArt`, `getTranscodeDecision`,
  `getTranscodeStream`
* **Similarity:** `getSimilarSongs`, `getSimilarSongs2`,
  `getSonicSimilarTracks`, `findSonicPath`
* **Annotations:** `star`, `unstar`, `setRating`, `scrobble`,
  `reportPlayback`, `getStarred`, `getStarred2`
* **Lists/queues:** `getRandomSongs`, `getSongsByGenre`, `getTopSongs`,
  `getNowPlaying`, `getPlayQueue`, `savePlayQueue` (+ `*ByIndex` aliases)
* **Playlists:** full CRUD
* **Lyrics:** `getLyrics`, `getLyricsBySongId`

Advertised extensions: `transcodeOffset`, `formPost`, `songLyrics`,
`sonicSimilarity`, `playbackReport`, `apiKeyAuthentication`,
`indexBasedQueue`.

Quirks encoded here: non-Latin artists bucket to `#` in indexes; empty wrappers
are omitted; `search3` with an empty query is Symfonium's full sync; XML and
JSON share one struct with different encoders.

---

## 14. Rust compute plane

### FFI contract

```c
struct SoncoreAnalysis *soncore_analyze_track(const char *path);
void soncore_free_analysis(struct SoncoreAnalysis *);
const char *soncore_dsp_version(void);

void *soncore_embedder_new(const char *audio_model, char *err, int cap);
int   soncore_embedder_load_text(void *e, const char *model, const char *tok, char *err, int cap);
int   soncore_embed_track(void *e, const char *path, float *out, int cap, char *err, int ecap);
int   soncore_embed_text(void *e, const char *text, float *out, int cap, char *err, int ecap);
void  soncore_embedder_free(void *e);
int   soncore_embedding_dim(void);
int   soncore_embedding_available(void);
```

The header is generated by cbindgen, so Go never hand-maintains struct offsets.
The embedder is an opaque `*mut c_void` (a boxed Rust value) — the header never
describes a Rust type. All entry points catch panics and return errors through
caller-provided buffers, so there are no allocations to free on the error path.

### Decoding and analysis (always available)

```
symphonia decode → mono downmix → streaming linear resample to 11,025 Hz
  ├─ EBU R128 loudness at the ORIGINAL rate → LUFS
  └─ STFT 1024/256 Hann → 43 onset frames/s
       ├─ spectral flux → zero-padded tempogram → BPM + confidence
       ├─ chroma 65–2000 Hz → Krumhansl-Schmuckler → key + Camelot
       └─ centroid, rolloff, ZCR, dynamic range, 8 octave-band shares
```

**Tempo history (important).** The first version autocorrelated the flux and
then folded the result into 70–180 BPM. That destroyed a correct measurement:
a sparse film cue measured **67.46 BPM**, the fold doubled it to **134.92**, and
a “fast” filter then surfaced a slow song. Worse, at 43 frames/s a 120 BPM beat
is 21.53 frames, so the 1× autocorrelation peak falls between samples while the
2× peak lands near-integer — plain autocorrelation reports 60 for 120.
Replaced with a **zero-padded tempogram** (Hann the envelope, FFT to ≥2× length,
pick the strongest peak in 40–210 BPM, parabolic refinement, confidence =
peak prominence). **Never re-introduce folding.** Verified: the offending track
now reads **67.07 BPM** with higher confidence.

**Key**: chroma → Krumhansl-Schmuckler over 24 rotations; Camelot mapping lives
in Rust (`8A` etc.) so every consumer shares one wheel.

### Embeddings (optional, `--features embed`)

```
3 × 10 s windows at 30 / 75 / 120 s
  → 48 kHz mono (streaming, bounded)
  → repeat-pad / reflect-pad, periodic Hann, FFT 1024, hop 480
  → |X|² (513 bins) × 64 Slaney mel filters (50 Hz–14 kHz)
  → 10·log10(max(x, 1e-10))
  → CLAP audio tower [1, 1, 1001, 64] → 512-d → L2
  → mean over windows → L2
```

Three details that are easy to get wrong and were verified numerically:

* **The mel STFT is f64.** With f32 the roundoff floor sits around −53 dB,
  above the true energy of the top mel bands; 8 of 64 bands became arithmetic
  noise. Diffed against HuggingFace's reference: max **0.01 dB**, correlation
  **1.000000**.
* **No mean/std standardisation.** The reference `rand_trunc` path applies none.
* **Three fixed windows, not random crops.** `rand_trunc` would make
  re-analysis non-deterministic; fixed windows make the same file produce the
  same embedding.

**Text tower** (126 MB int8 + 2 MB tokenizer) embeds prompts into the same 512-d
space, enabling zero-shot semantic search. It is loaded optionally; without it,
prompt retrieval falls back to metadata and clusters.

**Packaging.** `ort` links ONNX Runtime **statically** (`ldd` shows no
`onnxruntime`), so the binary stays single-file. Costs: ~46 MB binary,
`-lstdc++` in cgo flags, and a build-time ORT download when the feature is on.
The models are never bundled; the operator supplies them.

**Concurrency.** `Session::run` needs `&mut self`, so each session is guarded by
a Go mutex. **Audio and text have separate sessions and separate mutexes**
(`Embedder::new_text`): prompt embedding never queues behind a 1.2 s audio pass.
ONNX Runtime allows exactly one `Environment` per process, so it is created once
and borrowed by both sessions — never call `ort::init()` twice.

---

## 15. Similarity layer

Two vector spaces, both in `vec0`:

| Space | Width | Source | When |
|---|---|---|---|
| acoustic | 22 | hand-designed projection of features | always |
| embedding | 512 | CLAP audio tower | when a model is configured |

### The 22-d acoustic vector

| # | Component | Formula (raw, pre-weight) | Weight |
|---|---|---|---|
| 0 | tempo | `log2(bpm/120)` clamp ±1 | 1.00 |
| 1 | energy | `2e−1` | 1.20 |
| 2 | brightness | `2b−1` | 1.00 |
| 3 | acousticness | `2a−1` | 1.00 |
| 4 | vocal presence | `2v−1` | 0.70 |
| 5 | loudness | `2·(lufs+24)/24−1` | 0.80 |
| 6 | dynamic range | `2·dr/20−1` | 0.50 |
| 7 | centroid | `log2(max(c,100)/1000)/3` | 0.80 |
| 8 | rolloff | `log2(max(r,200)/2000)/3` | 0.50 |
| 9 | ZCR | `2·zcr/0.25−1` | 0.60 |
| 10–11 | key | `cos/sin(2π·pc/12)` | 0.90 |
| 12 | mode | +1 minor / −1 major | 0.60 |
| 13 | peak | `2·peak−1` | 0.20 |
| 14–21 | octave bands | `log2(share/0.125)/2` | 1.30 |

Weighted, then L2-normalised. Distance is L2 on unit vectors, mapped to
similarity `(cos+1)/2`. This space is coarse by design and exists as the
always-available fallback: two equally loud, equally bright tracks from
different genres look alike to it.

### Preference and fallbacks

Every similarity request picks one space: embeddings when both endpoints have
them, acoustic otherwise. `getSimilarSongs2` degrades to album/artist
neighbours when a track has no vector at all.

### Versioning

* `track_audio_features.analyzer_version` is compared to `db.AnalyzerVersion`
  at boot; older rows are deleted, which drops their acoustic vector via trigger
  and lets the backfill recompute. Bump the constant whenever a descriptor
  changes meaning.
* Embeddings carry their model name; rows from another model are deleted at
  boot so two incompatible spaces never mix.
* A changed file (`file_mtime`) drops features, acoustic vectors **and**
  embeddings (triggers 0004/0006/0008).

---

## 16. Analyzer pipeline

```
scanner OnIndexed(trackID, path)
   → non-blocking enqueue (dropped if the queue is full)

analyzer workers (default 1)
   → dsp.Analyze(path)
   → UpsertAudioFeatures + acoustic vector
   → embed track if an embedder is configured and no embedding exists
```

* **Lossy enqueue by design.** A dropped job leaves the track with no feature
  row, so the backfill finds it. A scan never blocks on analysis.
* **Backfill** walks `tracks LEFT JOIN features` in batches, with a `seen` set;
  without it, in-flight tracks are re-queued every pass (it once queued 54 jobs
  for 20 tracks).
* **Skip rows.** Undecodable formats (Opus in symphonia 0.5) are recorded as
  `analyzer = 'unsupported:<ext>'` and leave the backlog. Transient failures
  write nothing and retry later.
* **Re-analysis skips embeddings** when one already exists (the audio did not
  change), so a version bump costs ~1.2 s/track, not another embedding pass.
* **Shutdown drains** in-flight work before exit.

Measured: ~1.2 s per track for analysis alone; 200–380× realtime. A 2k-track
library re-analyses in ~40 min on one worker.

### Inspection

* `GET /api/tracks/{id}/analysis` — raw features, the 22 **named** components,
  the active space, and ten nearest neighbours.
* `POST /api/tracks/{id}/reanalyze` — delete the feature row and queue one
  track, bypassing the library backfill.

These exist because tuning a DSP feature without them means writing throwaway
Go tests to print numbers.

---

## 17. Lyrics waterfall

Order: **embedded tag → `.lrc` sidecar → cached row → LRCLIB → NetEase → QQ**.

* Local sources are authoritative and never touch the network.
* First network success is persisted in `track_lyrics`
  (`structured_json` + `plain_text`); later requests read SQLite.
* Total miss writes `source='negative'` with `negative_until = now + 14 days`.
* Concurrent requests for one track are single-flighted.
* Each provider gets 6 s; the chain is configurable; `none` = offline only.
* **Plain lyrics become untimed lines.** Clients render `synced=false` documents
  line by line; an empty `line` array shows nothing. This bug hid embedded
  lyrics entirely.
* **Decorated titles are retried cleaned**: `Song (Remix)`, `Song - Remastered`,
  `Song feat. X` → `Song`. Without it, exact lookups fail on real libraries.
* Providers: LRCLIB (documented), NetEase and QQ (unofficial, fragile, good for
  CJK). Bilingual translations are detected but not emitted yet.

---

## 18. Mix engine (`internal/mix`)

Pure, deterministic, two stages:

1. **Selection — maximal marginal relevance.** Each pick maximises
   `λ·relevance − (1−λ)·maxSimToPicked`, with `λ = 1 − diversity`. Relevance is
   cosine to a seed centroid (up to 3 tracks per seed artist) or a prior when
   there are no seeds. `MaxCandidates` caps the pool after relevance is computed
   (400–600 for interactive callers), so selection stays bounded as the library
   grows.
2. **Ordering — greedy, then 2-opt.** Greedy takes the nearest remaining track
   by `0.45·key + 0.35·tempo + 0.20·energy`; 2-opt then reverses segments while
   the total transition cost drops, removing the end-of-playlist cliff greedy
   leaves. Key cost uses Camelot adjacency: same key 0, relative 0.1, adjacent
   1/6, wheel `d/6`, cross-mode `(d+1)/7`. Tempo cost is `|log2(b/a)|/0.25`;
   missing values cost 0.3.

Every step reports `relevance`, `transition`, `keyRelation`, `bpmDelta`, so the
UI can show “adjacent” or “+2 BPM”.

**Hard BPM/energy filters exist only in saved mixes**, where the user sets them
in the editor. A prompt never creates one.

---

## 19. Hybrid prompt retrieval (`internal/vibe`)

Three independent signals, fused with reciprocal rank fusion (k = 60):

1. **Lexical** — tokens vs artist, album, genre, title.
   * ASCII matches on **word boundaries** (`night` cannot match `Nightcore`).
   * Metadata stopwords (`live`, `remaster`, `disc`) never seed a match.
   * **Mood words** (`night`, `love`, `world`, `dark`…) are blocked from
     *metadata* matching but still reach the semantic layer and still match
     genre tags.
   * CJK matches by substring (no spaces in those scripts).
   * Weights: artist 3.0, genre 2.0, album 0.7, title 0.5 (each as a flat
     `w/(k+1)` contribution).
2. **Cluster grounding** — a matched genre or artist becomes a centroid in
   embedding space; its kNN (weight 1.2 / 1.5) pulls in tracks that *sound* like
   the cluster without carrying the tag.
3. **Semantic** — CLAP text embedding → kNN against audio embeddings (weight
   2.0). When the lexical layer matched tracks, the query is **blended with
   their acoustic centroid** (0.6 audio / 0.4 text), which anchors non-English
   prompts in real sound.

Fusion scores become the selection prior; the mix engine then orders the result.
No numeric filter is ever derived from a prompt.

**Measured behaviour on the live library:**

| Prompt | Result |
|---|---|
| `fast` | 124–172 BPM, energy 0.7–0.85 |
| `chill late night` | 46–130 BPM, low energy |
| `ethereal forest folk` | sparse ambient, energy 0.07–0.58 |
| `sad piano` | piano pieces |
| `DOUDOU` | artist + album + similar |
| `aggressive metal` | metal genres + similar artists |

Known limit: Japanese prompts are weak (CLAP's text training is mostly English);
CJK metadata still contributes. Numbers like `bpm:120-130` are deliberately not
parsed — that is the class of bug ADR-039 removed.

---

## 20. Saved mixes and publishing

A saved mix stores `prompt_text`, seed/include artist ids, optional energy/BPM
ranges, `diversity_factor`, and `refresh_interval_mins`.

* **A prompt mix regenerates through `mixSteps`**, i.e. the same hybrid
  retriever as the preview, with the mix's diversity and only the explicit
  editor ranges. Using a different generator is why saved mixes once contained
  different songs; a regression test compares preview and saved track-for-track.
* The preview returns the `diversity` it used; the UI stores it. The default
  preview and detail count is 20, so the same request produces the same order.
* **Publish to Subsonic** materialises the mix into `playlists` +
  `playlist_items` (`is_dynamic=1`, `smart_mix_id`). Publishing twice updates the
  same playlist. `DELETE …/publish` removes it.
* A 10-minute ticker refreshes published mixes whose interval elapsed
  (`0` = manual). `POST /api/mixes/{id}/refresh` forces one. Regeneration reuses
  `mixSteps`, so the playlist never diverges from the editor.
* **Snapshot semantics.** Subsonic has no dynamic playlists: Symfonium sees the
  playlist after its next sync, not live, and offline downloads keep old tracks
  until re-synced.

---

## 21. Recommendation playlists (`internal/recommend`)

Clusters alone are segmentation, not recommendation. The engine crosses sound
clusters with listening history:

| Kind | Rule | Threshold |
|---|---|---|
| `cluster` ×3 | k-means over the neighbourhood of the user's plays; ordered by similarity to the centre with harmonic transitions | ≥8 embedded tracks |
| `rediscover` | not played ≥30 days **and** (≥80 % completion, or ≥2 plays when no position is available) | ≥5 tracks |
| `fresh` | never played, nearest to the completion-weighted taste centroid | ≥5 played tracks, ≥8 unplayed |
| `repeat` | started ≥3 times in 30 days, no skip veto | ≥5 tracks |
| `genre` ×≤2 | a real tag with ≥25 tracks, ranked by what the user plays | tag-backed |
| `preset` ×≤2 | CLAP text prompt whose best match clears the floor and whose vector is the closest to the taste centroid | measured floor |

* **The playlists start from listening.** With ≥5 played tracks, k-means runs
  over the plays themselves and each region expands into the nearest library
  tracks; a new genre claims its own playlist instead of being outvoted by
  library density. With no history it falls back to clustering the library.
* **Co-listening.** Sessions (explicit id, or plays <30 min apart) become an
  artist graph; tracks by artists you play together get up to +0.18 prior.
* **Shape.** Cluster playlists are reshaped into an energy arc (peak ~65 %) with
  swaps that must also keep the transition cost down.
* **Cluster names are stable slots** (`For You · Mix 1`…`Mix 3`): clients match
  imported playlists by name, so a descriptive rename would create a copy. The
  descriptor (genre/artist/mood) and the seed artists are in the reason. Genre
  anchors and presets keep their tag/prompt names, which are stable by nature,
  and generated playlist ids are remembered per key even across deletion
  (ADR-051).
* **Every playlist explains itself.** A one-sentence reason is stored in the
  playlist comment (visible in Symfonium) and in `/api/recommendations`
  ("Because you played IVE — this sits right next to it.").
* **Covers.** `coverArt` is a 2×2 collage of the playlist's first four albums,
  composed in Go and cached; the id carries a content hash so a regenerated
  playlist gets a new URL. Generated playlists are `readonly` and expose
  `validUntil` (next refresh deadline).
* **Explicit signals beat inferred ones.** Two skips in 14 days or a one-star
  rating removes a track from generated playlists; a star or 4–5 stars raises
  its selection prior; play influence decays with a 14-day half-life.
* Playlists are materialised and owned by the user, so they appear in
  Symfonium. Regeneration rewrites items and **keeps the playlist id**.
* A 30-minute scheduler generates missing recommendations at boot and refreshes
  when `refresh_interval_mins` elapses (daily for clusters/anchors/presets,
  6 h for Fresh and Rediscover). It also refreshes **early** when the listener
  has played five new distinct tracks (or ten plays) since the last generation,
  which is what stops a pre-listening set from staying library-shaped all day.
  `POST /api/recommendations/refresh` forces it.

Live output on the test library, after four K-pop plays: clusters `K-Pop & Pop`,
`Rock & Metal`, `Uptempo` (each opening with a played artist), anchors `K-Pop`
and `Pop`, and one preset (`Hip-Hop`, the nearest after `K-Pop` was covered by
the anchor) — six playlists with unique names.
`Chinese Folk` is absent because the library does not contain that music; the
quality floor in ADR-044 refuses to invent it.

**From listening, not density.** Clusters are computed inside the neighbourhood
of the user's plays (`listeningPool`) and seeded from played tracks, so they
move as the user listens; anchors rank listens above library size, and presets
are ordered by the taste centroid. With no history the library's own structure
is used, so a new account still gets playlists (ADR-045). Discovery — music the
user has *not* played — is `Fresh Finds`' job, not the clusters'.

---

## 22. Listening telemetry

`playback_events` stores one row per play: `played_ms`, `completion_ratio`,
`was_skipped`, `started_at`, `session_id`, `counted`.

* **Idempotent counting.** Clients may send a Subsonic `scrobble` *and* an
  OpenSubsonic `reportPlayback`, and our own UI sends a now-playing ping plus a
  stopped report. Reports for the same user+track within 30 minutes are merged
  (max position, recomputed ratio/skip); `counted` guarantees counters move
  once.
* **Completion needs a position.** `reportPlayback` carries `positionMs`;
  a bare scrobble does not. The built-in player sends `reportPlayback` on pause
  and stop, so completion and skip detection are real for web playback.
  Scrobble-only clients still count plays.
* Plays without positions are **unknown**, not zero: completion averages exclude
  them, the taste centroid gives them half weight, and `Rediscover` accepts
  repeated plays as evidence of love.
* `/api/stats` reports `events` and `positioned`; the Telemetry page warns when
  less than half the plays carried a position.
* `/api/history` returns recent plays with completion and skip flags.

A replay of the same track within 30 minutes merges into the previous event, so
repeat-one listening is slightly undercounted. That is the price of never
double-counting a normal play.

---

## 23. Web UI

Svelte 5 (Runes) + TypeScript + Vite + Tailwind v4, compiled into
`internal/webui/dist` and embedded with `go:embed`.

| Route | Contents |
|---|---|
| `/` | prompt bar + chips, hybrid preview, **For You** shelf, jump back in |
| `/library` | tracks with BPM/Camelot/quality badges, albums, artists |
| `/mixes` | saved mixes list |
| `/mixes/:id` | editor (diversity, energy, BPM, cadence), publish/refresh, track list |
| `/now-playing` | immersive cover, ambient colour, acoustic pills, synced lyrics |
| `/stats` | coverage, recent plays, completion leaderboard, skip rate |
| `/login` | session login |

**Player store** (`web/src/lib/player.svelte.ts`) owns the only `<audio>`:
queue, shuffle, repeat, seek, volume, quality switch (reloads in place),
`navigator.mediaSession` metadata and handlers, scrobble at start,
`reportPlayback` on pause/stop, and a `finishedToken` guard so one play is not
reported twice.

**Ambient colour**: a 12×12 canvas samples the cover and writes
`--ambient-primary` / `--ambient-muted`; saturated/lightness are clamped so text
stays legible, and `prefers-reduced-motion` disables animation.

**Serving**: assets are immutable with hashed names, HTML is `no-cache`, and the
SPA is mounted **after** `/rest`, `/api` and `/healthz`. A test asserts
`/rest/ping` never returns HTML. The bundle is ~38 kB JS + ~6 kB CSS gzipped.

**Session API** (`/api/*`): cookie auth, JSON-only mutations, claims in the
request context. `GET /api/tracks/{id}/analysis`, `/api/history`,
`/api/recommendations`, mix CRUD/publish/refresh, `/api/vibe/query`,
`/api/stats`, and admin-only `/api/users` (list/create/update/delete).

Sessions are re-checked against `users` on every request, so disabling or
deleting an account (or demoting an admin) takes effect immediately instead of
waiting for the JWT to expire; the admin bit is read from the database, not the
token.

Gaps: no browser automation (the API contract is tested; the UI is
build/serve-verified only).

---

## 24. Deployment

Reference topology (also what `test.soncore.net` runs):

* `soncore.service` — dedicated system user, `EnvironmentFile=/etc/soncore/soncore.env`,
  `WorkingDirectory=/var/lib/soncore`, hardened as in §10.
* NGINX vhost → `127.0.0.1:4534`, `proxy_buffering off`, 24 h stream timeouts.
* TLS: Let's Encrypt for direct domains; **Cloudflare Origin CA** (valid to
  2041) for proxied ones. A proxied hostname cannot renew via HTTP-01, so the
  LE lineage is removed when switching to the proxy.
* `SONCORE_TRUST_PROXY=true` behind a proxy; the client IP comes from
  `X-Forwarded-For`/`X-Real-IP`.
* The library is mounted read-only; only `/var/lib/soncore` is writable.
* One file in the library is `oracle:navidrome 664`; the service joins the
  `navidrome` group rather than changing library permissions.

**Operational notes**

* Local diagnosis from the host: `curl --resolve test.soncore.net:443:127.0.0.1`
  hits nginx directly. With the Cloudflare Origin cert, add `-k` (it is not
  publicly trusted). Through the proxy, resolve the CF edge IP and use the
  public certificate normally.
* The host has no working DNS resolver in this environment; use DoH or
  `--resolve` rather than `getent`.
* `journalctl -u soncore -f` is the log. `/healthz` is unauthenticated.

---

## 25. Build, test, verification

```bash
make build       # pure Go + stub DSP (works without Rust)
make build-dsp   # Rust staticlib (no ONNX) + go build -tags soncore_dsp
make build-embed # + ONNX Runtime and CLAP support (downloads ORT on first build)
make web         # Svelte build -> internal/webui/dist
make check       # vet + Go tests + Rust tests
make check-dsp   # Rust build + vet + tagged Go tests + Rust tests
```

* `go test ./...` and `go build ./...` must pass **without Rust** (the stub).
* Build tags: `soncore_dsp` for the real binding; the embedder symbols exist in
  every build and report unavailability when the Rust feature is off.
* Changing Rust features does not invalidate Go's build cache, so the binary is
  stamped with `-X main.buildFeatures=…` (visible in the startup log) to force a
  relink. Changing the UI requires `make web` **and** `make build`.
* Rust tests: 17 with `embed` (including the tempo click-track test, band-share
  tests, mel reference checks). Go: 10 packages; `internal/vibe`,
  `internal/mix`, `internal/recommend`, `internal/db` carry the substantive
  suites.

**Verification numbers that matter**

| Check | Result |
|---|---|
| Scan 1,931 files / rescan | 41 s / 56 ms |
| Analysis | ~1.2 s per track, 200–380× realtime |
| Tempo regression track | 134.95 → **67.07 BPM** |
| Mel vs HuggingFace reference | 0.01 dB max, correlation 1.000000 |
| CLAP separation | same album 0.953 vs cross-genre 0.844 |
| Transcode 128k | 3,120,849 B @ 128.2 kbps for 194.8 s |
| Binary | 11 MB stub / 16 MB DSP / 46 MB with embeddings |
| UI bundle | ~44 kB gzipped |

---

## 26. Quirks and landmines

Everything here has bitten us or will bite the next person.

**Tempo / DSP**

* Never fold tempo into a range. The 70–180 fold turned a correct 67 into 134.
* Plain autocorrelation at 43 fps misreads 120 BPM as 60; the tempogram exists
  for that reason.
* A tempo prior centred at 120 makes slow music worse — it was tested and
  rejected.
* The mel STFT must stay f64 (f32 floor at −53 dB corrupts 8 bands).
* Fixed embedding windows (30/75/120 s), never random crops; determinism matters.
* Octave ambiguity is real; `bpm_confidence` is the honest signal.

**ONNX / Rust**

* ORT is statically linked; `-lstdc++` is required in cgo flags.
* `Session` is not concurrency-safe; each session has its own Go mutex.
* **Only one `ort::Environment` per process.** Creating a second fails with
  "only one environment is allowed per process"; `shared_env()` leaks one and
  both sessions borrow it.
* `panic = "unwind"` is mandatory for `catch_unwind`.
* Models are not bundled and are not small (33 MB + 121 MB + 2 MB).
* `tract` cannot load this export; do not try to "simplify" by dropping `ort`.

**SQLite / vec0**

* `vec0` has no UPSERT and no foreign keys — DELETE+INSERT and triggers.
* `vec0` has **no FTS5-style `optimize` command** (it errors with "table has no
  column named v"). Compaction means rebuild/reinsert or `VACUUM`, not
  `INSERT … VALUES ('optimize')`.
* A vector dimension lives in `db.VectorDim`, `similar.Dim`, and the migration.
* Changing a dimension means recreating the table.
* The `sqlite3` CLI cannot open the database.
* Writes are single-writer; do not write from parse workers.

**Analysis lifecycle**

* Bump `db.AnalyzerVersion` when a descriptor's meaning changes.
* The backfill needs its `seen` map or it re-queues in-flight work.
* Embeddings are skipped on re-analysis, but a changed file drops them via
  trigger 0008 — keep that trigger.
* Unsupported formats are recorded, not retried forever.

**Prompts**

* Word-boundary matching, metadata stopwords, mood words blocked from metadata.
* CJK matches by substring; two-rune words are meaningful.
* Never map a prompt word to a numeric threshold.
* Japanese prompts are weak (English-biased text model).
* Saved prompt mixes must use `mixSteps`, or preview and saved diverge.

**Playlists / counting**

* Published and recommended playlists are snapshots; clients only update on
  sync, and offline downloads keep old tracks.
* Keep playlist ids stable across refreshes.
* Play counting is idempotent: 30-minute merge + `counted`.
* A bare scrobble has unknown completion, not zero.

**Web / auth**

* `/rest` accepts the session cookie **only** when no Subsonic credentials were
  supplied; a rejected credential must never fall back.
* The SPA is mounted last; new routes must be registered before it.
* Mutations require `application/json`; DELETE has no body.
* The session cookie is `SameSite=Strict` and `HttpOnly`.
* The admin password is scrubbed from the env after bootstrap; there is no
  rotation endpoint yet.

**Build / deployment**

* Go's build cache ignores the Rust archive; `buildFeatures` forces relinks.
* UI changes need `make web` + `make build`.
* The Cloudflare Origin cert is not publicly trusted: local `curl` needs `-k`.
* A proxied hostname cannot renew LE via HTTP-01.
* The host has no local DNS resolver; use `--resolve`/DoH.
* One library file needed the `navidrome` group.

---

## 27. Decision index

45 ADRs, grouped. Read `docs/DECISIONS.md` for context and consequences.

**Shape:** 001 one binary (Go + Rust/cgo) · 002 Go owns concurrency · 003
`mattn/go-sqlite3` · 004 WAL + single writer · 005 UUIDv5 ids · 006 JSON default,
XML supported · 011 staticlib + rlib + unwind · 012 build-tagged stub · 028
sqlite-vec statically linked · 031 Svelte 5 + `go:embed` · 032 ONNX behind an
optional feature, static · 036 session cookie on `/rest`.

**Auth/security:** 007 sealed plaintext for token auth · 008 Argon2id + AES-GCM ·
018 no `WriteTimeout` · 040 idempotent plays.

**Library/media:** 009 direct play unless `format` · 010 `-vn` always · 017
immutable cover ETag · 019 omit empty XML wrappers · 020 bounded scan workers ·
021 `bitRate` is kbps · 023 sqlite-vec over a vector DB · 025 staleness triggers.

**Analysis:** 013 Camelot in Rust · 014 11,025 Hz mono, 600 s · 024 unsupported
formats as skip rows · 026 bounded/lossy analysis · 029 acoustic v1 →
embeddings v2 · 030 analysis versioning · 033 audio tower only, three windows ·
037 tempogram, never fold · 038 inspection endpoint.

**Discovery:** 034 MMR + harmonic ordering · 035 deterministic prompt parser
(superseded in practice by 039) · 039 hybrid retrieval (+ acoustic anchoring of
non-English prompts) · 041 recommendation playlists · 044 genre anchors,
semantic presets and the measured preset floor · 045 clusters seeded and bounded
by listening.

**Scaling/ordering:** 042 separate text session · 043 bounded pools + 2-opt.

**Deferred:** 015 queue cursor migration · 016 lyrics waterfall · 022 in-process
ONNX (superseded by 032) · 027 romanised/CJK search (backlog).

---

## 28. What is pending

**Immediate queue (agreed, not built):**

1. **Password-change endpoint** — admins can reset any password; users cannot
   change their own yet.
2. **`smart_mixes` refresh loop** — saved prompt mixes are regenerated through
   the hybrid retriever; the scheduled refresh is the remaining piece.
3. **Browser automation** — Playwright/Cypress for the UI; today only the API is
   contract-tested.
4. **ffmpeg PCM fallback (B-2)** — Symphonia cannot decode Opus, so one file in
   the reference library is an `unsupported:` skip row and can never enter a
   mix.

**Recently landed:** the acoustic map (`/explore`), the lyrics waterfall and
Now Playing rebuild, client-safe ids, custom playlist covers, and the optional
container packaging (`Dockerfile`, `compose.yml`).

**Backlog (documented in `docs/BACKLOG.md`):**

* **B-1 Romanised/CJK search** — shadow `search_text` columns, Rust
  transliteration, initials; designed, not scheduled.
* **B-2 ffmpeg decode fallback** for Opus/APE/WavPack analysis.
* **B-3 Expose analysis via OpenSubsonic** (BPM/key/LUFS on `Child`).
* **B-4 Lyrics hardening** — circuit breaker, bilingual emission, response hash.
* **B-5 Similarity calibration/whitening** — after embeddings settle.
* **B-6 Vector maintenance** — compaction; A* for `findSonicPath`.
* **B-7 MERT + model fetch/verify helper.**
* **B-8 Local LLM for prompt rewriting** (optional; hybrid retrieval reduced the
  need).

**Open questions, now answered**

* *Clusters weighted by taste?* Yes — by sample weight, not filtering: every
  embedded track stays assignable, but completed tracks pull up to 3× and
  skipped ones 0.5× on the centroid.
* *How many playlists?* Capped at 10 (3 clusters + Rediscover + Fresh + 2 genre
  anchors + 2 presets). Clients render a flat list; more buries manual
  playlists.
* *Non-English prompts with an English-biased text tower?* No translation
  model. The text query is blended with the acoustic centroid of the tracks the
  lexical layer matched (0.4 text / 0.6 audio), which anchors it in real sound.
* *Refresh cadence?* A 30-minute scheduler generates anything whose interval
  elapsed. Clusters, anchors and presets default to daily; Fresh and Rediscover
  default to **6 h** so a track just played leaves Fresh the same day.
  `POST /api/recommendations/refresh` forces all of them.

---

## 29. How to work on it

Read `AGENTS.md` for the rulebook. The short version:

1. `go vet ./...` and `go test ./...` must pass without Rust.
2. Rust changes need `cargo test` (and `cargo clippy --all-targets
   --features embed`).
3. Anything touching scan, stream, analysis, or lyrics needs a real-library
   smoke test.
4. New schema → new migration; never edit an applied one.
5. New automatic behaviour must degrade gracefully and be explainable.
6. Never turn language into numeric filters; never fold tempo; never re-embed
   unchanged audio.
7. Update the docs that own the change: README (user-visible), DEVELOPMENT
   (status), DECISIONS (new ADR), ARCHITECTURE (runtime design), BACKLOG
   (deferred), this file (the whole picture).

---

## 30. Glossary

| Term | Meaning |
|---|---|
| **OpenSubsonic** | community extension of the Subsonic API; Soncore speaks 1.16.1 |
| **Symfonium** | the reference Android client |
| **Symphonia** | the Rust decoder crate used by the compute plane |
| **LUFS** | EBU R128 integrated loudness |
| **Camelot wheel** | key notation (`8A`) used for harmonic mixing |
| **Chroma** | 12-bin pitch-class energy profile |
| **Tempogram** | frequency-domain tempo estimate from the onset envelope |
| **CLAP** | audio–text model; 512-d shared embedding space |
| **MERT** | music-specific embedding model (deferred) |
| **`vec0`** | sqlite-vec virtual table for kNN |
| **MMR** | maximal marginal relevance (relevance vs novelty) |
| **RRF** | reciprocal rank fusion across retrieval signals |
| **`is_dynamic`** | playlist marker; contents are rewritten by the server |
| **`counted`** | playback event flag; guards one play, one count |

---

*End of document. If something here disagrees with the code, the code wins —
then fix the document.*
