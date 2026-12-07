# Architecture decision records

Decisions are numbered and immutable. If a decision changes, add a new ADR that
supersedes it rather than rewriting history. Status is one of **Accepted**,
**Superseded**, **Proposed**, or **Rejected**.

---

## ADR-001 — One binary: Go control plane + Rust compute plane over cgo

**Status:** Accepted

**Context.** Soncore needs both a rich HTTP/SQLite/concurrency layer and
CPU-bound DSP/ML kernels. A separate analysis service would add deployment
complexity, IPC, and failure modes that a self-hosted single-user server does
not need.

**Decision.** Build a Go binary that links a Rust `staticlib` through cgo. Go
owns the process; Rust is a library.

**Consequences.**

* One artifact to install, one systemd unit, one log stream.
* cgo is mandatory, so a C toolchain is a build requirement.
* The FFI surface must be tiny and manually audited; it is.
* Cross-compilation becomes harder. Acceptable: target is a specific x86-64
  home server.

---

## ADR-002 — Go owns concurrency; Rust kernels are synchronous

**Status:** Accepted

**Context.** Async Rust (`tokio`) inside a cgo library creates nested runtimes,
lifetime hazards, and cancellation ambiguity at the FFI boundary.

**Decision.** Rust exposes blocking, single-threaded-per-call functions. It
spawns no threads and holds no global mutable state. Go decides how many calls
run concurrently.

**Consequences.**

* No nested runtimes, no `Send`/`Sync` gymnastics across the boundary.
* Panic containment is straightforward (`catch_unwind` around the whole body).
* Go's worker pool is the only scheduling policy.

---

## ADR-003 — `mattn/go-sqlite3` instead of `modernc.org/sqlite`

**Status:** Accepted

**Context.** `modernc` is pure Go and easier to cross-compile. `mattn` is cgo
but is the de-facto driver and is required for native extensions.

**Decision.** Use `github.com/mattn/go-sqlite3`.

**Consequences.**

* `sqlite-vec` (M3) can be loaded as a native extension.
* The binary already needs cgo for Rust, so the purity of `modernc` buys
  nothing.
* Must keep `CGO_ENABLED=1` in every build path.

---

## ADR-004 — SQLite WAL with a single logical writer

**Status:** Accepted

**Context.** Scans, API reads, playback telemetry, and analysis all touch the
database concurrently. SQLite allows one writer at a time.

**Decision.** Open with `_journal_mode=WAL`, `_synchronous=NORMAL`,
`_busy_timeout=10000`, `_foreign_keys=on`, `_txlock=immediate`. Serialise
scanner writes in one goroutine; let readers use the pool.

**Consequences.**

* No `SQLITE_BUSY` storms during scans.
* Scan transactions stay short, so readers never block for long.
* A crashed process recovers from the WAL automatically.

---

## ADR-005 — Deterministic UUIDv5 IDs

**Status:** Accepted

**Context.** Random IDs churn every rescan and break client-side caches,
playlists, and offline downloads.

**Decision.** Derive IDs with UUIDv5 from stable keys: relative file path for
tracks, artist name for artists, `(album artist, album)` for albums.

**Consequences.**

* Rescans are idempotent and cache-friendly.
* Renaming a file changes its track ID. Accepted: that is genuinely a new
  object from the client's perspective.
* ID generation must be stable across platforms (normalised path separators).

---

## ADR-006 — JSON by default, XML fully supported

**Status:** Accepted

**Context.** OpenSubsonic allows `f=json` or `f=xml`. Some clients only speak
XML; Symfonium prefers JSON.

**Decision.** Default to JSON (`SONCORE_DEFAULT_FORMAT`), honour `f=xml`, and
share the same Go structs for both encoders.

**Consequences.**

* One source of truth for field names and optionality.
* XML quirks (empty wrappers, attribute vs element) must be handled explicitly
  in the envelope layer.

---

## ADR-007 — Subsonic token auth forces sealed plaintext passwords

**Status:** Accepted

**Context.** Subsonic token auth verifies `md5(password + salt)`. A one-way
hash is insufficient; the server needs the plaintext at verification time.

**Decision.** Store two representations per user: an Argon2id hash for the Web
UI and an AES-256-GCM sealed plaintext under `SONCORE_SECRET_KEY` for Subsonic
token auth.

**Consequences.**

* A stolen database without the key cannot recover passwords.
* Key loss invalidates Subsonic auth for all users; the key is persisted at
  `data/secret.key` (mode `0600`) to survive restarts.
* Legacy `p=` remains supported but HTTPS-gated.

---

## ADR-008 — Argon2id for Web UI, AES-256-GCM vault for Subsonic

**Status:** Accepted

**Context.** The two auth paths have different requirements: one needs a slow
one-way hash, the other needs reversible storage.

**Decision.** Argon2id for interactive login; AES-256-GCM with a random nonce
per record for the reversible vault.

**Consequences.**

* Standard, well-understood primitives.
* The vault key must be exactly 32 bytes; the loader accepts hex, base64, or
  raw text and validates length.
* Nonces are stored alongside ciphertext; never reused.

---

## ADR-009 — Direct play unless `format` is explicitly requested

**Status:** Accepted

**Context.** Transcoding everything wastes CPU and breaks gapless playback and
seek accuracy. Clients often send `maxBitRate` even when they can play the
original.

**Decision.** `stream` with no `format` serves the original file with Range
support. Only an explicit `format` triggers ffmpeg.

**Consequences.**

* Bit-perfect playback and correct `206` responses by default.
* Clients that want transcoding must ask for it.
* `download` always serves the original.

---

## ADR-010 — `-vn` on every transcode

**Status:** Accepted

**Context.** A FLAC with embedded cover art, transcoded to MP3 without `-vn`,
produced a 7.8 MB / 177 kbps stream instead of 5.63 MB / 128 kbps: ffmpeg
copied the picture into the ID3 tag.

**Decision.** Always pass `-vn` and drop non-audio streams before encoding.

**Consequences.**

* Output size and bitrate match the request.
* Clients fetch cover art via `getCoverArt`, not from the audio container.

---

## ADR-011 — Rust crate is `staticlib` + `rlib`, `panic = "unwind"`

**Status:** Accepted

**Context.** Go needs a static archive to link; `cargo test` needs an rlib.
`catch_unwind` does not work with `panic = "abort"`.

**Decision.** `crate-type = ["staticlib", "rlib"]` and `panic = "unwind"` in the
release profile.

**Consequences.**

* One crate serves both linking and unit tests.
* Binary size grows slightly versus abort-on-panic; correctness wins.
* The FFI boundary catches panics and returns an error result instead of
  aborting the server.

---

## ADR-012 — Build tags with a stub for the DSP binding

**Status:** Accepted

**Context.** `go build ./...` and `go test ./...` must work on machines without
Rust or the static archive, including CI and casual contributors.

**Decision.** Put the real binding in `dsp_cgo.go` behind `//go:build
soncore_dsp`; provide `dsp_stub.go` behind `//go:build !soncore_dsp` that
reports unavailability.

**Consequences.**

* Default builds are pure Go and fast.
* Analysis is opt-in until the release build enables the tag.
* The stub and real binding must keep identical signatures; a compile error is
  the enforcement mechanism.

---

## ADR-013 — Camelot mapping lives in Rust

**Status:** Accepted

**Context.** Key is computed as a pitch class + mode. Every consumer (API, vibe
engine, UI) needs the same Camelot code.

**Decision.** Rust returns `key_index`, `key_is_minor`, and the 4-byte Camelot
string. The mapping table lives in `lib.rs` with unit tests.

**Consequences.**

* No duplicated mapping logic in Go or JavaScript.
* Changing the wheel means changing Rust and rebuilding the staticlib.
* The FFI struct carries both the raw key and the display code.

---

## ADR-014 — Analysis at 11,025 Hz mono, 600 s cap, streaming resampler

**Status:** Accepted

**Context.** Full-rate stereo analysis of a long DJ set can allocate hundreds
of megabytes and take minutes on an N150.

**Decision.** Decode fully for loudness/peak, but downmix to mono, resample to
11,025 Hz with a streaming linear resampler, and cap analysis at 600 s.

**Consequences.**

* Memory per analysis is bounded (~26 MB worst case) regardless of file size.
* Frequencies above ~5.5 kHz are ignored; acceptable for BPM, key, and coarse
  timbre.
* Loudness is still measured at the original rate for EBU R128 accuracy.

---

## ADR-015 — Play-queue cursor in its own migration

**Status:** Accepted

**Context.** `play_queue` stores `(user_id, position, track_id)`. Subsonic's
`getPlayQueue` also returns the current index and playback position.

**Decision.** Add `0002_play_queue_meta.sql` with `current_index` and
`position_ms` rather than overloading the queue rows.

**Consequences.**

* Queue contents and cursor evolve independently.
* `savePlayQueue` writes both atomically in one transaction.
* Old databases upgrade cleanly because migrations are append-only.

---

## ADR-016 — Lyrics waterfall with a negative cache

**Status:** Accepted (M2)

**Context.** Embedded/sidecar lyrics are sparse. External providers (LRCLIB,
NetEase, QQ) are rate-limited and sometimes wrong.

**Decision.** Resolve in order: embedded tag → `.lrc` sidecar → cached row →
LRCLIB → NetEase → QQ. Store the winning result in `track_lyrics`. On total
failure, write a negative-cache row with `negative_until = now + 14 days`.

Additional rules learned in implementation:

* Local sources are always authoritative and never touch the network.
* Lookups are single-flighted per track so concurrent requests do not multiply
  provider calls.
* Plain (unsynced) lyrics are expanded into untimed lines. OpenSubsonic clients
  render `synced=false` documents line by line, so an empty `line` array shows
  nothing even though lyrics exist.
* Decorated titles (`(Tcherere Tchê, Tchê)`, `- Remastered`, `feat. X`) are
  retried with a cleaned variant; exact matching alone fails on real libraries.

**Consequences.**

* One lookup per track per provider window, not per client request.
* Users still get lyrics offline when a tag or sidecar exists.
* Provider-specific parsing stays behind the `Provider` interface, and each
  gets an independent 6 s budget.
* A false negative is cached for 14 days; clearing `track_lyrics` forces a
  retry.

---

## ADR-017 — Cover art: immutable ETag, on-demand resize

**Status:** Accepted

**Context.** Re-encoding covers on every request is wasteful; serving a
low-resolution cover to a high-DPI client is ugly.

**Decision.** Extract the best embedded image (fallback to
`cover/folder/front/album.*`), resize through ffmpeg on first request, cache by
content hash, and serve with an immutable `ETag`.

**Consequences.**

* ~1 ms cached responses, ~107 ms first hit for a 400 px resize.
* A cover change requires a new content hash/ETag; in-place mutation is not
  supported.
* Cache growth is bounded by the library's distinct covers.

---

## ADR-018 — No `WriteTimeout` on the HTTP server

**Status:** Accepted

**Context.** Audio streams are long-lived. A global write timeout would kill
legitimate playback.

**Decision.** Leave `WriteTimeout` unset; keep `ReadHeaderTimeout` (10 s) and
`IdleTimeout` (2 min).

**Consequences.**

* Long streams work.
* Slow-client abuse is mitigated at the proxy (NGINX) and by header timeouts.
* Handlers that stream must respect request cancellation themselves.

---

## ADR-019 — Omit empty XML wrappers

**Status:** Accepted

**Context.** Clients differ in how they treat `<artists/>` versus a missing
element. Navidrome's XML output omits empty optional arrays; Symfonium is
happy either way, but some clients are not.

**Decision.** Use a custom `ExtensionList` marshaller and drop unused empty
`Child` arrays from responses.

**Consequences.**

* Cleaner XML, fewer client quirks.
* Struct tags alone are not enough; the envelope layer owns this behaviour.
* Any new optional array must be checked against this rule.

---

## ADR-020 — Scanner uses bounded parse workers and a single writer

**Status:** Accepted

**Context.** Parsing 1,931 files with tags + ffprobe is CPU/IO heavy. Writing
from many goroutines fights SQLite's single-writer model.

**Decision.** `NumCPU/2` parse workers feed one writer goroutine that batches
upserts in transactions.

**Consequences.**

* Full scan ~41 s on an N150; unchanged rescan ~56 ms.
* Streaming stays responsive during scans.
* Worker count is configurable (`SONCORE_SCAN_WORKERS`).

---

## ADR-021 — `bitRate` is kbps everywhere

**Status:** Accepted

**Context.** ffprobe reports bits per second; Subsonic's `bitRate` is kilobits
per second. A factor-of-1000 bug is easy to introduce.

**Decision.** Convert at the probe boundary and store kbps in `tracks.bitrate`.

**Consequences.**

* API responses match client expectations.
* Any new probe consumer must not re-convert.

---

## ADR-022 — In-process ONNX Runtime for embeddings (M3)

**Status:** Superseded by ADR-032 (which keeps the decision and adds the
packaging detail)

**Context.** CLAP and MERT inference could run in a Python sidecar, but that
adds a second runtime, model server, and deployment surface.

**Decision.** Link ONNX Runtime from the Rust crate and run inference in the
same synchronous call model.

**Consequences.**

* Still one binary (plus model files).
* Inference latency is bounded per call; Go's analyzer pool controls
  concurrency.
* Model files live under `data/models/` and are not embedded in the binary.

---

## ADR-023 — `sqlite-vec` instead of an external vector database

**Status:** Proposed (M3)

**Context.** Similarity search needs approximate nearest-neighbour over a few
thousand 512-dimensional vectors. A separate service (Qdrant, Milvus) is
overkill.

**Decision.** Use the `sqlite-vec` extension in the existing SQLite database.

**Consequences.**

* No extra process, no sync problem, transactional with track metadata.
* Rebuilds are cheap at library scale.
* Requires the native extension to be available at runtime/build time.

---

## ADR-024 — Undecodable formats are recorded as skip rows

**Status:** Accepted (M2)

**Context.** symphonia 0.5 decodes FLAC, MP3, AAC, ALAC, Vorbis, PCM and
ADPCM, but has **no Opus decoder**. Other containers (APE, WavPack) are also
unsupported. Retrying them on every scan would burn CPU forever; treating them
as hard failures would pollute error logs.

**Decision.** The Rust decoder prefixes undecodable container/codec errors with
`unsupported:`. The Go analyzer maps that to `ErrUnsupported` and writes a
`track_audio_features` row with `analyzer = 'unsupported:<ext>'`.

**Consequences.**

* Skipped tracks leave the backfill backlog and are never retried.
* The skip is visible in the database, so a future decoder (or an ffmpeg
  fallback) can find and re-queue them:
  `DELETE FROM track_audio_features WHERE analyzer LIKE 'unsupported:%'`.
* Transient failures (I/O, corruption) are **not** marked and are retried.

---

## ADR-025 — Staleness is enforced by a SQLite trigger

**Status:** Accepted (M2)

**Context.** Enqueue from the scanner is lossy: if the analysis queue is full
the job is dropped. A stale feature row would then survive until something
else evicted it, and the backfill only looks for tracks with *no* row.

**Decision.** `trg_tracks_features_stale` deletes the `track_audio_features`
row whenever `tracks.file_mtime` changes.

**Consequences.**

* Re-indexed files are always re-analyzed, even if the enqueue was dropped.
* The invariant lives in one place instead of in every write path.
* `UpsertTrack` sets `file_mtime` on every update, but the `WHEN OLD.file_mtime
  <> NEW.file_mtime` clause prevents spurious deletes.

---

## ADR-026 — Analysis is bounded, lossy, and never blocks a scan

**Status:** Accepted (M2)

**Context.** Analyzing 1,931 tracks while serving audio must not starve the
event loop or exhaust memory on a 4-core N150.

**Decision.**

* Enqueue from `scanner.OnIndexed` is non-blocking and drops on a full queue.
* The worker pool defaults to **one** worker (`SONCORE_ANALYZE_WORKERS`).
* Backfill walks pending rows in batches of 256.
* Per-call memory is bounded by the decoder's 600 s / 11,025 Hz mono cap
  (~26 MB), independent of file length.
* Shutdown waits for in-flight analyses (`Analyzer.Stop`) so results are not
  lost mid-write.

**Consequences.**

* Scans keep their ~41 s / ~56 ms numbers regardless of analysis backlog.
* A dropped job is recovered by the next backfill, not by luck.
* Throughput is ~200–380× realtime per worker, so a large library completes in
  the background over tens of minutes without user-visible impact.

---

---

## ADR-027 — Romanised/CJK search is a server-side index, not client work

**Status:** Proposed (backlog B-1)

**Context.** Search is a literal `LIKE '%q%'` over artist/album/track names.
A user typing `ryujin` cannot find `류진`, `zhou jielun` cannot find `周杰倫`,
and `bjork` cannot find `Björk`. The library is CJK-heavy in exactly the
catalogs Symfonium users care about.

Clients cannot fix this: they receive a search string, send it to
`/rest/search3`, and render the reply. They have no transliteration data and no
way to re-rank results they never received. The matching happens in our SQL.

**Decision.** Add a normalised `search_text` shadow column to `artists`,
`albums` and `tracks`, populated by a Rust `search_normalize` kernel (NFKC,
case fold, diacritic strip, script transliteration, space-free and initials
variants). Normalise the incoming query with the same function and match
against `search_text`.

Rejected alternatives:

* *Do it in the client.* Impossible without shipping the library and
  per-script tables; also requires a Symfonium release we do not control.
* *FTS5 immediately.* `mattn/go-sqlite3` omits FTS5 unless built with
  `-tags sqlite_fts5`, which would break the plain `go build` contract.
  `LIKE` over a shadow column is fast enough at library scale; FTS5/trigram is
  a later optimisation.

**Consequences.**

* Every OpenSubsonic client gains romanised search at once, with no client
  change.
* One more FFI entry point and one migration, plus a backfill pass.
* Japanese kanji readings remain imperfect (dictionary gives Chinese pinyin);
  kana, Hangul, Hanzi-common and Cyrillic are solid.
* Ranking must change from `ORDER BY name` to relevance once variants exist.

---

## ADR-028 — sqlite-vec is statically linked into the binary

**Status:** Accepted (M3)

**Context.** Similarity needs k-nearest-neighbour over a few thousand vectors.
Running a vector database (Qdrant, Milvus) would add a second service and a
sync problem. The pure-SQL alternative — scan every row and compute distance in
Go — is fine at 2k tracks but degrades linearly and duplicates the index.

**Decision.** Use `github.com/asg017/sqlite-vec-go-bindings/cgo`, which compiles
the extension into the process and registers it with `vec.Auto()` at driver
init. `track_vectors` is a `vec0` table.

**Consequences.**

* No external service, no `.so` to install, transactional with track metadata.
* `go build` now requires cgo for the DB layer (it already did for
  `mattn/go-sqlite3`).
* Two vec0 limitations became design constraints:
  * **No UPSERT** — writes are DELETE+INSERT in one immediate transaction.
  * **No foreign keys** — deletion is wired with triggers on `tracks` and
    `track_audio_features`.
* The `sqlite3` CLI cannot open the database without the extension loaded, so
  ad-hoc inspection must go through the server or a small Go program. Worth
  knowing before debugging.
* `vec0` cannot change a column width in place; a dimension change means
  recreating the table (migration `0006` did exactly that).

---

## ADR-029 — Hand-crafted acoustic vectors are v1, embeddings are v2

**Status:** Accepted (M3)

**Context.** The similarity endpoints and the kNN substrate could ship before
any ONNX model is downloaded, using features the analyzer already computes.

**Decision.** Build `track_vectors` from 22 hand-crafted dimensions: tempo,
energy, brightness, acousticness, vocal presence, loudness, dynamic range,
centroid, rolloff, ZCR, key (cos/sin), mode, peak, and 8 octave-band shares.
Weights bias the space, and each vector is L2-normalised.

Rejected for now: per-library standardisation/whitening. It would spread the
similarity scores, but it adds a global-stats dependency and vector rebuild
policy for a model that a learned embedding replaces anyway. Do it after real
embedding data exists, if it is still needed.

**Consequences.**

* All similarity endpoints work today, with no model download and no ONNX
  runtime.
* Quality is **coarse**. Two equally loud, equally bright tracks from different
  genres score 0.9+ against each other; same-album neighbours only sort
  reliably for material with distinct timbre. This is documented as a known
  limitation rather than hidden.
* The band-share descriptor is the one addition that measurably helped: relative
  octave energy is loudness-invariant and separates guitar-forward from
  synth-forward mixes.
* Swapping in CLAP embeddings changes what `UpsertTrackVector` receives, not the
  table shape, the endpoints, or `findSonicPath`.

---

## ADR-030 — Analysis rows carry a version, and old rows self-invalidate

**Status:** Accepted (M3)

**Context.** The vector backfill only looks for tracks with *no* feature row.
Adding `band_shares` therefore left every previously analysed track with NULL
bands forever: the row existed, so nothing re-analysed it, and the vectors were
silently built from incomplete data.

**Decision.** `track_audio_features.analyzer_version` stores
`db.AnalyzerVersion`. At boot the analyzer deletes rows whose version is lower
than the current constant, which (via the delete trigger) also drops their
vectors; the normal backfill then recomputes both.

**Consequences.**

* Changing what a descriptor means is a one-line constant bump, not a manual
  migration or a "please re-run analysis" note in the release.
* A version bump costs a full re-analysis (measured ~1 s per track; ~30 min for
  a 2k-track library). That is the correct trade: wrong data is worse than a
  background job.
* Skip markers (`unsupported:<ext>`) are invalidated too, so a new kernel gets
  a chance at previously undecodable files.

---

## ADR-031 — The Web UI is Svelte 5 + Tailwind embedded with `go:embed`

**Status:** Proposed (M4 design; not implemented)

**Context.** The first-party UI could be Rust/WASM (Leptos) or a compiled
JS/TS bundle embedded in the Go binary.

Leptos's main advantage is end-to-end Rust type sharing via `#[server]` with an
Axum backend. Soncore has a **Go** backend and a **JSON protocol**
(OpenSubsonic) that already has a stable schema, so that advantage does not
apply. Meanwhile Leptos brings 30–90 s incremental rebuilds, macro-heavy views,
and `web-sys` friction for the exact browser APIs this UI needs (`<audio>`, Web
Audio, Canvas, `navigator.mediaSession`).

**Decision.** Svelte 5 (Runes) + TypeScript + Vite + Tailwind CSS v4, built to
static assets and embedded with `//go:embed`. Node.js is a build-time
dependency only, never a runtime one.

**Consequences.**

* Sub-second HMR for the work that will dominate this milestone: layout, motion,
  colour, typography.
* Direct, idiomatic browser audio APIs; media keys and lock-screen controls via
  `navigator.mediaSession`.
* One binary at runtime, served from memory, with content-hashed immutable
  assets and precompressed `.br`/`.gz`.
* SPA fallback must be registered **after** `/rest/*`, `/api/*`, `/healthz`,
  otherwise it shadows the API. This needs an explicit routing test.
* `make build` must keep working without Node: no `dist/` means a clear 404 or a
  placeholder page, not a broken build.
* The UI cannot share Go types; the OpenSubsonic JSON schema is the contract and
  must be treated as one (types generated or hand-maintained in TS).

Design details: [WEBUI.md](WEBUI.md).

---

## ADR-032 — ONNX Runtime is statically linked behind an optional feature

**Status:** Accepted (M3)

**Context.** ADR-022 chose in-process ONNX Runtime. The practical question was
how to package it without breaking the single-binary rule or offline builds.

Options considered:

* **Pure-Rust inference (`tract`).** No external runtime, but it could not load
  the CLAP export: BatchNormalization and PermuteAxes shape rules fail to unify
  the model's symbolic dimensions, even with `with_ignore_value_info`. Fixing
  that means preprocessing models or patching tract — fragile and outside our
  control.
* **`ort` with `load-dynamic`.** Works, but needs `libonnxruntime.so` beside the
  binary: a second artifact to ship and a path to manage.
* **`ort` with `download-binaries` (chosen).** Verified on this machine: the
  resulting binary has **no `onnxruntime` in `ldd`** and 1,882 `Ort*` symbols,
  i.e. ORT is linked statically. One artifact, as before.

**Decision.** Put `ort` behind a cargo feature (`embed`), off by default.
`make build-embed` enables it. The model is **never bundled**: it is a file the
operator points `SONCORE_EMBED_MODEL` at.

**Consequences.**

* `cargo build`, `cargo test` and `make build` still work offline; only
  `--features embed` downloads ORT (first build only) and needs network.
* The cgo link flags gained `-lstdc++`, and the binary grew from ~15 MB to
  ~55 MB.
* Model licensing and size stay the operator's choice; we do not redistribute
  weights.
* If the feature is off, the FFI symbols still exist and report
  "unavailable", so one staticlib interface serves both builds and Go needs no
  extra build tag.
* Every failure path degrades: no feature, no model, bad model, or a decode
  error all fall back to acoustic vectors instead of failing startup.

---

## ADR-033 — CLAP audio tower only, three deterministic windows

**Status:** Accepted (M3)

**Context.** CLAP ships an audio tower and a text tower. MERT is the
music-specific alternative and was in the original M3 scope.

**Decision.**

1. **Audio tower only.** Similarity never compares audio to text, so the
   501 MB text tower is dead weight.
2. **int8-quantised export by default** (34 MB vs 117 MB fp32) — measured
   separation is good enough for ranking, and it keeps the model cache small.
3. **Three fixed windows** at 30 s, 75 s and 120 s, mean-pooled. HuggingFace's
   `rand_trunc` samples a random crop, which would make embeddings
   non-deterministic across re-analysis.
4. **MERT is deferred** (BACKLOG B-7). It is another ~300 MB model with no
   ONNX export we can verify here; CLAP already separates same-album from
   cross-genre by 0.11 cosine.

**Consequences.**

* ~1.2 s per track on the N150, so a 2k-track library embeds in ~38 min in the
  background.
* Deterministic embeddings: re-running analysis on unchanged audio is a no-op,
  and vectors are comparable across restarts.
* Tracks shorter than 30 s still embed (repeatpad), but with less signal.
* Long tracks are sampled, not fully covered; a 12-minute ambient piece may
  embed from three unrepresentative windows. Accepted for v1.

---

## ADR-034 — Mix generation: MMR selection, greedy harmonic ordering

**Status:** Accepted (M4)

**Context.** A "vibe mix" must be both relevant (sounds like the seed) and
listenable (no jarring tempo or key jumps). Those goals conflict: pure
nearest-neighbour produces 20 tracks that all sound the same, while pure
randomness ignores the seed.

**Decision.** Two separate stages in `internal/mix`:

1. **Selection — maximal marginal relevance.** Each pick maximises
   `λ·relevance − (1−λ)·maxSimilarityToPicked`, with `λ = 1 − diversity`.
   Relevance is cosine to the seed centroid (mean of up to 3 tracks per seed
   artist), or a play-count prior when a mix has no seeds.
2. **Ordering — greedy nearest-neighbour walk.** Starting from the most
   relevant track, each step picks the remaining track with the lowest
   transition cost: `0.45·key + 0.35·tempo + 0.20·energy`, where key cost uses
   Camelot adjacency (`8A→9A` = adjacent, `8A→8B` = relative).

**Consequences.**

* Diversity is a single 0..1 knob that behaves predictably (tested: at 0 it
  stays inside the seed cluster, at 0.9 it leaves it).
* Transitions are explainable: every step carries `keyRelation` and `bpmDelta`
  so the UI can show "adjacent" or "+2 BPM".
* Greedy, not optimal: a true TSP-style ordering would be marginally smoother
  and much more complex. For 20–50 tracks the difference is not audible.
* Deterministic: ties break on track ID, so the same mix regenerates
  identically. That matters for caching and for tests.

---

## ADR-035 — The vibe prompt parser is deterministic, with no model

**Status:** Superseded by ADR-039 (the keyword parser was replaced by hybrid
retrieval; the "no external model" principle carries over)

**Context.** The Web UI hero bar invites natural language ("ethereal forest
folk + late-night Cure"). The obvious implementation is an LLM call.

**Decision.** No external model, no network. The parser extracts:

* artist names by matching known library names, longest first;
* energy/tempo keywords from a fixed table (`chill` → max energy 0.45,
  `energetic` → min 0.60, `slow` → max 100 BPM, …);
* explicit `bpm:120-130` ranges.

Everything it applied is returned in an `applied` array, and a prompt that
matches nothing sets `unmatched: true` so the UI can offer chips instead of
inventing a mix.

**Consequences.**

* Nothing leaves the box; the feature works offline and for privacy-sensitive
  libraries.
* The behaviour is debuggable and testable (`parseVibe` is pure).
* It will disappoint users who type full sentences and expect understanding.
  The UI must frame it as filters, not conversation.
* A small local model can replace `parseVibe` later behind the same response
  shape; that is an additive change (BACKLOG B-8).

---

## ADR-036 — `/rest/*` also accepts the Web UI session cookie

**Status:** Accepted (M4)

**Context.** The embedded UI must play audio through `/rest/stream`, show cover
art via `/rest/getCoverArt`, fetch lyrics via `/rest/getLyricsBySongId` and
scrobble. Every one of those endpoints requires Subsonic credentials
(`u`/`s`/`t` or `p=`), which the browser does not have — it only has an
`HttpOnly` session cookie. Shipping the user's password to the browser, or
minting Subsonic tokens from the vault, would both be worse.

**Decision.** In `dispatch`, when no Subsonic credentials were supplied at all
(`auth.ErrNoCredentials`), resolve the `soncore_session` JWT cookie into a
`Principal` with `MethodSession`. If Subsonic credentials *were* supplied and
rejected, fail as before.

**Consequences.**

* `<audio src="/rest/stream?id=…">` and `<img src="/rest/getCoverArt?id=…">`
  work with cookies, including HTTP Range requests (verified: `206`).
* The browser cannot read the cookie (HttpOnly) and the cookie is
  `SameSite=Strict`, so the fallback does not widen the CSRF surface.
* A rejected credential never silently falls back — tested explicitly, because
  a fallback that masks bad auth would confuse real Subsonic clients.
* This is an extra auth path to keep in mind: `Authenticator` still owns
  credential verification, `principalFromSession` owns only session resolution.

---

## ADR-037 — Tempo from a zero-padded tempogram, never folded

**Status:** Accepted (M4 follow-up)

**Context.** Tempo was estimated by autocorrelating the spectral-flux envelope
at ~43 frames/s (hop 256 at 11,025 Hz), then folding the result into 70–180 BPM.
Two defects compounded:

* A 120 BPM beat has a 21.53-frame period. The 1× autocorrelation peak falls
  between samples while the 2× peak lands near an integer lag, so "strongest
  lag" reports **60 BPM**.
* The fold then doubled anything under 70: a correct **67.46 BPM** measurement
  of a sparse film cue became **134.92**, which passed a "fast" filter and
  surfaced a slow song.

Verified on a real file: raw autocorrelation said 67.46, the fold said 134.92.

**Decision.** Replace autocorrelation peak-picking with a **tempogram**: Hann
the flux envelope, zero-pad it to at least 2× its length, take the magnitude
spectrum, and pick the strongest local maximum in 40–210 BPM, refined by a
parabolic fit. Confidence is the peak's prominence above the band mean. **No
folding.** `AnalyzerVersion` bumped to 2 so every track is recomputed.

**Consequences.**

* 67 BPM stays 67; 180 BPM is no longer halved. Synthetic click tracks at
  67/90/120/150/180 all measure within 2 BPM (unit test).
* Frequency resolution is ~0.001 Hz, so no octave tie-break heuristic is needed
  for the material that broke the old code.
* Genuine half/double ambiguity still exists (music is ambiguous); the estimate
  is now the strongest pulse, and `bpm_confidence` says how strong.
* Re-analysis of the test library takes ~40 min per worker; embeddings are
  preserved because the audio did not change.

---

## ADR-038 — Inspection endpoint before tuning

**Status:** Accepted (M4 follow-up)

**Context.** Tuning features meant writing throwaway Go tests to print numbers.
The 22-d acoustic vector is hand-designed and inspectable; the 512-d CLAP
embedding is not (only its behaviour is). Both need a window into the server.

**Decision.** `GET /api/tracks/{id}/analysis` returns the raw features, the
named 22 components, and the track's ten nearest neighbours in the active
space. `POST /api/tracks/{id}/reanalyze` queues one track, bypassing the
library-wide backfill.

**Consequences.**

* Verifying a DSP change is one HTTP call, not a test harness.
* `reanalyze` deletes the feature row first, so it cannot be mistaken for a
  no-op; the acoustic vector follows via trigger and the embedding is skipped
  (the audio did not change).
* The endpoint is authenticated and read-only apart from `reanalyze`.

---

## ADR-039 — Prompt retrieval is hybrid; prompts never become numeric filters

**Status:** Accepted (M4 follow-up)

**Context.** Mapping words to thresholds ("fast" → `bpm >= 128`) produced
confidently wrong results: a 67 BPM cue stored as 134 passed the filter.
Zero-shot CLAP text alone is not enough either — it handles descriptive sonic
language but not poetry ("ethereal forest folk"), and it knows nothing about
*this* library's vocabulary.

**Decision.** `internal/vibe` fuses three independent signals with reciprocal
rank fusion, then the mix engine only *orders* the result:

1. **Lexical** — prompt tokens vs artist / album / genre / title.
   * matching is word-boundary (so "night" cannot match "Nightcore");
   * metadata stopwords ("live", "remaster") and mood words ("night", "love")
     are blocked from name matching, but still reach the semantic layer;
   * CJK matches by substring, since those scripts have no word boundaries.
2. **Cluster grounding** — a matched genre or artist becomes a centroid in
   embedding space, and its kNN pulls in tracks that *sound* like the cluster
   without carrying the tag.
3. **Semantic** — CLAP text tower embedding → kNN against audio embeddings.

Explicit numeric ranges only exist in *saved* mixes, where the user sets them in
the editor. A prompt cannot create a hard filter.

**Consequences.**

* "chill late night" no longer routes to Nightcore because of a substring; it
  returns slow, low-energy tracks.
* "fast" returns 124–172 BPM material without any threshold, because the text
  tower and the audio embeddings agree on what fast sounds like.
* "ethereal forest folk" returns sparse ambient pieces even though no tag says
  "ethereal".
* Japanese prompts are weak (CLAP's text training is mostly English); this is a
  model limitation, not an architecture one, and metadata matching still helps.
* Every signal is explainable: the response carries `applied` entries such as
  `genre: folk`, `sounds like artist: DOUDOU`, `semantic prompt`.
* When the lexical layer matched something, the semantic query is **blended
  with the acoustic centre of the matched tracks** (0.6 audio / 0.4 text). This
  anchors non-English prompts in real acoustic space, where the English-biased
  text encoder is weak.
* **A saved mix with `prompt_text` regenerates through this same path**, using
  its stored `diversity_factor` and only the numeric ranges the user set in the
  editor. Saving must not swap in a different algorithm — that is what made the
  preview and the saved mix disagree. A regression test compares the two
  track-for-track.

---

## ADR-040 — Published mixes are materialised playlists; play counting is idempotent

**Status:** Accepted (M4 follow-up)

**Context.** Two related gaps:

1. Subsonic/OpenSubsonic has **no dynamic playlists** — `getPlaylist` returns a
   fixed list of song IDs. A smart mix could therefore never reach Symfonium
   without being written as a real playlist.
2. Clients report a play more than once: a Subsonic `scrobble` plus an
   OpenSubsonic `reportPlayback`, and our own UI sends a now-playing ping
   followed by a stopped report. Counting each message double-counts plays and
   splits one play across two history rows.

**Decision.**

* **Publish** (`POST /api/mixes/{id}/publish`) materialises the mix into
  `playlists` + `playlist_items`, with `is_dynamic = 1` and `smart_mix_id` set.
  Publishing twice updates the same playlist (identified by `smart_mix_id`),
  never duplicates it. `DELETE .../publish` removes it.
* **Refresh**: a 10-minute ticker regenerates published mixes whose
  `refresh_interval_mins` has elapsed (`0` = manual only). `POST
  /api/mixes/{id}/refresh` forces it. Regeneration reuses `mixSteps`, so the
  playlist stays identical to what the editor shows.
* **Counting**: `playback_events.counted` marks the row that already moved
  `play_count`/`skip_count`, and a play reported within a 30-minute window for
  the same user+track is merged (max position, recomputed ratio/skip) instead
  of inserted.

**Consequences.**

* Symfonium sees the mix after its next playlist sync; it is a snapshot, not a
  live query. Refreshing the server does not change a playlist already open in
  the client, and offline downloads keep the old tracks until re-synced.
* Replaying the same track within 30 minutes merges into the previous event, so
  repeat-one listening is slightly undercounted. Accepted in exchange for
  never double-counting a normal play.
* The web player now reports `positionMs` on stop/pause, so `completion_ratio`
  and skip detection are real; a bare scrobble counts as a completed play.

---

## ADR-041 — Recommendation playlists: clusters × history, materialised and refreshed

**Status:** Accepted (M4 follow-up)

**Context.** Prompts are one-shot. The user asked for playlists that maintain
themselves, and for them to differ by the sonic cluster they come from.

Clusters alone are **segmentation**, not recommendation: a "Metal" cluster is a
genre bucket that says nothing about the listener. The second axis is history —
what is finished, repeated, skipped, forgotten, or never heard.

**Decision.** `internal/recommend` generates four kinds of real playlists:

| Kind | Selection |
|---|---|
| `cluster` × k (default 3) | k-means over the 512-d embeddings; each cluster ordered by similarity to its centre (harmonic ordering via the mix engine) |
| `rediscover` | played ≥ 30 days ago **and** either ≥ 80 % completion or ≥ 2 plays when the client sends no position |
| `fresh` | never played, nearest to the completion-weighted taste centroid (needs ≥ 5 played tracks) |

* Playlists are always materialised (`is_dynamic`, owned by the user) so
  Symfonium sees them; regeneration rewrites items in place and keeps the same
  playlist id.
* A 30-minute scheduler generates missing recommendations at boot and
  regenerates when `refresh_interval_mins` (default 1440) elapses. `POST
  /api/recommendations/refresh` forces it.
* **Naming** uses the tracks actually in the playlist: a genre covering ≥ 25 %,
  else an artist covering ≥ 20 %, else a tempo/energy label
  ("Soft Downtempo", "Driving Uptempo"). Coverage is measured on the 30 shown
  tracks, not the whole cluster — measuring the cluster produced "For You · Pop 2".
* Deterministic: k-means++ with a fixed seed and sorted ids; ties break on id.
* **Taste-weighted**: every embedded track stays eligible, but its pull on the
  centroid is weighted — 1.0 unplayed, 1.5 for a position-less play, up to 3.0
  for a completed track, 0.5 if skipped. Clusters lean toward what the listener
  finishes without blinding themselves to unplayed music.

**Consequences.**

* With only scrobbles (no positions), `cluster` and `fresh` still work, and
  `rediscover` uses repetitions as the "loved" signal. Completion, skip
  detection and taste weighting only improve when a client sends
  `reportPlayback` with `positionMs` — the Telemetry page shows the coverage.
* Clusters follow the library's *density* only when the account has no
  history; with plays they are computed inside the listening neighbourhood
  (ADR-045). Naming prefers real tags over mood labels (ADR-044).
* Adding/removing a cluster deletes the now-stale playlist on the next refresh.

---

## ADR-042 — Prompt embedding uses its own ONNX session and mutex

**Status:** Accepted (M4 follow-up)

**Context.** `Session::run` takes `&mut self`, so Go serialised *all* inference
behind one mutex — background audio embedding (~1.2 s per track, including
decode) and interactive prompt embedding. A user typing into the omnibar while
a backfill ran could wait seconds for a query whose inference takes ~30 ms.

**Decision.** Build the text tower as a **separate embedder handle** with its own
session and its own mutex (`dsp.NewTextEmbedder`, Rust `Embedder::new_text`).
Audio keeps `Analyzer.embedMu`; text keeps `Analyzer.textMu`.

ONNX Runtime permits exactly one `Environment` per process, so the environment
is created once (`shared_env()`, leaked into a `OnceLock`) and both sessions
borrow it. A second `ort::init()` fails with "only one environment is allowed
per process" — that was a real bug during implementation.

**Consequences.**

* Prompt latency is independent of analysis load: the text session only serves
  prompts.
* Two model sessions instead of one: ~+150 MB RSS when both are loaded.
* The single-environment rule is now an invariant; never call `ort::init()`
  again.
* The combined handle (`load_text` on the audio embedder) still exists but is no
  longer used by the server.

---

## ADR-043 — Bounded candidate pools and 2-opt ordering

**Status:** Accepted (M4 follow-up)

**Context.** Two scaling problems:

1. MMR selection is `O(count × pool × selected)` and the seed-mix path pooled
   the entire library. At 2k tracks it is invisible; at 25k it competes with
   requests for SQLite and CPU.
2. Greedy nearest-neighbour ordering paints itself into a corner: the last few
   remaining tracks can have no harmonically reasonable predecessor, producing a
   jarring jump at the end of a playlist.

**Decision.**

* `mix.Params.MaxCandidates` caps the pool **after** relevance is computed,
  keeping the best. Interactive callers use 400–600.
* Ordering is greedy, then **2-opt**: reverse a segment when it lowers the total
  transition cost. For 20–30 tracks this is microseconds; the first track stays
  fixed (it is the most relevant).
* Recommendation and prompt callers pass the cap explicitly; `mix.Build` itself
  has no default, so small pools and tests behave exactly as before.

**Consequences.**

* Interactive work stays bounded as the library grows; the pool cap is the knob.
* Transition cliffs at the end of generated playlists are largely gone (tested
  on a crafted 100/150/101/151 BPM sequence: 149 → 51 cost).
* 2-opt is local, not optimal; a full TSP would be unnecessary for 20–30 items.

---

## ADR-044 — Tag-backed genre anchors, semantic presets, and one quality floor

**Status:** Accepted (M4 follow-up)

**Context.** ADR-041's clusters are honest but generic: three disjoint uptempo
partitions all got tempo/energy names ("Driving Uptempo", "Driving Uptempo 2",
"Uptempo") because the library is sparsely tagged and no artist covers 20 % of a
cluster. Clusters also answer "what sounds alike", not "what is this".

Two additions were wanted: playlists named after real genres (`K-Pop`, `Metal`)
and playlists named after things the library may not contain (`Chinese Folk`).
The second kind is where a generative system embarrasses itself, so the design
is a **quality gate**, not a cleverer prompt.

**Decision.**

1. **Genre anchors** are tag-backed. Any tag with ≥ 25 tracks earns
   `For You · <tag>`, best-ranked by similarity to the tag's centroid, capped at
   two anchors (a real tag is stronger evidence than a text match).
2. **Semantic presets** use the CLAP text tower against a fixed list of prompts
   (Metal, K-Pop, Chinese Folk, Jazz, Classical, Hip-Hop, Ambient, Electronic).
   At most two are created.
3. **One floor, measured, not guessed.** A preset is only created when the best
   match is ≥ **0.78** on the `(1+cos)/2` scale. Calibration on the reference
   library: `metal` → 0.815, `chinese folk` → 0.746. Below the floor, nothing is
   created — a prompt without a real match must not produce a plausible-looking
   playlist of the wrong music. `Options.PresetFloor` exists for tests and future
   tuning; the default is not a preference, it is a measurement.
4. Candidates are `top − 0.06`, at most `2 × size`, re-capped per artist, and a
   candidate that overlaps > 60 % of an existing generated playlist is skipped.
5. **Tag-pair naming for clusters.** A cluster whose single top tag is below
   25 % is named after its two most common tags when together they cover a
   quarter (`Pop & K-Pop`), before falling back to a tempo/energy label. Names a
   genre anchor will claim are **reserved**, so a fuzzy cluster label cannot
   shadow a precise tag-backed one.
6. Total generated playlists are capped at **10** (default; 3 clusters +
   Rediscover + Fresh + 2 anchors + 2 presets is the practical shape).

**Rejected: naming clusters with CLAP text prototypes.** It was implemented and
measured: the K-pop girl-group cluster's best label was "J-Pop" at 0.815 with
the runner-up at 0.796 (margin 0.019), and another cluster tied at 0.001. The
text tower cannot separate these clusters at this granularity, it cost 13 extra
text embeddings (~2.3 s) per refresh, and a looser gate would mislabel. Removed
rather than tuned. Tag pairs are dumber and truthful.

**Consequences.**

* `Chinese Folk` does not exist on the reference library because that music is
  not there; `Metal`, `K-Pop`, `Hip-Hop` do. The gate is doing its job.
* Presets depend on the embedding model: switching CLAP models re-calibrates the
  floor. Re-measure before changing `defaultPresetFloor`.
* Anchors and presets are materialised playlists (ADR-040/041) with stable keys,
  so they update in place instead of duplicating in the client's playlist list.

---

## ADR-045 — Recommendations start from listening, not from library density

**Status:** Accepted (M4 follow-up)

**Context.** After ADR-041/044 the playlists were still effectively
library-shaped: taste entered only as a centroid weight (1.0 unplayed → 3.0
completed), which is invisible against 1,900 unplayed tracks. Seeding k-means
from played tracks was not enough either — Lloyd iterations move a seed to the
local density, so a taste-seeded centroid was pulled into the metal region and
produced "For You · Metal" for a user who had only played folk.

**Decision.** All four inputs are taken from the history when it exists:

1. **Clusters are computed inside the listening neighbourhood.**
   `listeningPool` keeps the nearest `2 × size` tracks of each played track
   (capped), and k-means assigns only those. Seeding uses the played tracks
   with k-means++ D² spread. Rank is used instead of an absolute cosine because
   CLAP embeddings are anisotropic; "among the 60 nearest songs" is
   interpretable, "similarity > 0.8" is not.
2. **Genre anchors are ranked by listens first**, then by library size — a
   genre the user actually plays outranks a bigger one they ignore.
3. **Presets are ordered by similarity to the taste centroid**, and only the
   closest `maxPresets` are eligible (`candidatePresets`). If one of them is
   already covered by a genre anchor, the slot stays empty rather than being
   back-filled with a further-away prompt — otherwise the substitution quietly
   makes the slot library-driven again. The audio floor from ADR-044 still
   decides whether the library can back what survives.
4. **No history → unchanged library behaviour**, so a fresh account still gets
   something to play.

Also fixed while testing: `bestCandidate` keyed the used-name map on the bare
label (`k-pop`) while the anchor path checked the display name
(`for you · k-pop`), so the reservation never engaged and two playlists could
share a name. All name bookkeeping is now on the full display name, and a test
asserts uniqueness. Reserved anchor names follow the same listening ranking as
the anchors themselves.

**Consequences.**

* With four plays, the three clusters are three regions *around those songs*
  (K-pop girl groups, the J-rock/metal neighbours of a CHANMINA track, and the
  uptempo pop around them) instead of three library-sized buckets.
* A user whose listening is one narrow region gets fewer, more accurate
  clusters; discovery is `Fresh Finds`' job, not the clusters'.
* Turning recommendations on for a new account does not require any history,
  but the playlists only become personal once plays exist.
* `maxTasteSeeds` (64) caps the pool computation; scoring is O(tracks × seeds).

---

## ADR-046 — Covers, rituals, reasons, and explicit taste signals

**Status:** Accepted (M4 follow-up)

**Context.** Generated playlists were indistinguishable from empty tiles in
clients: OpenSubsonic playlists have a `coverArt` field and we did not emit one.
The recommender also had no concept of "the music you keep playing", could not
explain itself, and treated a skipped track as a mild weight rather than a veto.

**Decision.**

1. **Playlist covers.** `getPlaylists`/`getPlaylist` emit `coverArt`, a 640 px
   2×2 collage of the playlist's first four albums, composed in Go (no new
   dependency) and cached on disk. Playlists without readable art (or without
   tracks) get a deterministic gradient so the result is never an error.
2. **Cover ids are the bare playlist id** (`pl-<uuid>`). Symfonium 15.x asks
   for exactly that, ignoring any suffix the server returns, so a hashed id
   produced a 173-byte error envelope on every request. Because the URL is now
   stable per playlist, it is served with `Cache-Control: max-age=0,
   must-revalidate` and an `ETag` derived from `updatedAt/name/songCount`; the
   web UI's older `pl-<uuid>-<hash>` form is still accepted and rejects a wrong
   hash.
3. **`readonly` and `validUntil`.** Generated playlists are read-only in
   clients, and `validUntil` is the next refresh deadline so a client knows when
   its cached copy may be stale.
4. **On Repeat.** Tracks with ≥ 3 starts in 30 days, no recent skip veto, ordered
   by frequency then recency. This is the "you listen to this a lot" slot, as
   opposed to discovery.
5. **Reasons are user-facing data.** Every generated playlist carries a
   one-sentence reason, stored in the playlist `comment` (visible in Symfonium)
   and in `/api/recommendations`. It must describe the evidence, not the vibe.
6. **Explicit signals beat inferred ones.** Two recent skips (14 days) or a
   one-star rating removes a track from the generated catalogue until that
   changes; a star or 4–5 stars adds +0.12 to its selection prior; play
   influence decays with a 14-day half-life (floor 0.15) so current taste
   dominates last season's.

**Rejected.** Rendering the playlist name into the cover: it needs a font
renderer and makes localisation/renaming awkward. The name is already next to
the image in every client.

**Consequences.**

* The first request for a cover runs up to four ffmpeg resizes; afterwards it is
  served from disk under an immutable URL.
* A regenerated playlist gets a new cover id, so clients show fresh artwork
  without a cache purge.
* `readonly` hides edit affordances; a user who wants to edit a generated
  playlist must copy it in the client (deliberate).
* Skip vetoes are per-track and temporary; a track can return after the window.

---

## ADR-047 — Play-centric clusters, the co-listening graph, and the energy arc

**Status:** Accepted (M4 follow-up)

**Context.** Even after ADR-045, clusters were computed over a *library*
neighbourhood, so the largest region of the library dominated: a burst of a new
genre could be outvoted by 1,900 rock tracks. Ordering was purely transition
cost, which produces a technically smooth set with no shape, and nothing used
the fact that two artists are played back-to-back in the same session.

**Decision.**

1. **Cluster the plays, then expand.** With at least five distinct played
   tracks, k-means runs over the played tracks themselves
   (`k = min(clusters, plays/2)`), and each play region becomes a playlist by
   taking the nearest library tracks to that region's centroid. A new genre
   with a handful of plays claims a cluster by weight instead of competing with
   library density. Fewer than five plays falls back to the library clustering
   of ADR-045.
2. **Overlap dedupe.** Expansions can overlap; a playlist that shares more than
   60 % of its tracks with an earlier one is dropped.
3. **Co-listening graph.** Sessions are reconstructed from the client's
   `session_id` when present, otherwise from plays less than 30 minutes apart
   (cap 20 artists per session, 120 days, 5,000 events). Artist pairs that
   appear in a session get an edge; the normalised edge weight adds up to +0.18
   to a track's selection prior. This captures "these belong together" for this
   listener — a feature, a remix, an era — which cosine similarity cannot see.
4. **Narrative ordering.** Cluster playlists are reshaped into an energy arc
   (gentle rise, peak at ~65 %, fall) with a local search that only accepts
   swaps lowering `energy-arc error + transition cost`, so harmonic mixing is
   preserved.
5. **Evaluation.** `TestHeldOutTracksAreRecovered` hides part of a simulated
   play history and measures whether the generated set recovers it (70 % recall
   on the synthetic library), alongside the existing coherence/name tests.

**Consequences.**

* Clusters follow listening volume, not catalogue volume; a narrow history
  produces fewer, more accurate playlists.
* Co-listening is best-effort: without session ids it relies on time gaps, and
  short histories produce no graph (nil is safe).
* The arc reorders after MMR, so the most relevant track is no longer
  guaranteed to be first; the opener is the best energy/transition fit.
* All of this is deterministic for the same inputs and bounded (pools capped).

---

## ADR-048 — Cover art: case-insensitive folder lookup + keyless online fallback

**Status:** Accepted (M4 follow-up)

**Context.** 14 of 991 albums in the reference library had no cover: no embedded
picture and no folder image. Navidrome still showed art for them, because it
falls back to external providers. Separately, folder lookup only matched
`cover.jpg`/`Cover.jpg`; `COVER.JPG` or `Folder.PNG` were silently missed.

**Decision.**

* Folder lookup is **case-insensitive** over names and extensions
  (`cover, folder, front, album, albumart, albumartsmall, artwork, artist,
  back`), checking the track directory then its parent.
* When no local art exists, the cache asks **Deezer** (no key) and then
  **iTunes** (no key), validates the returned album/artist against the library
  row, downloads the image with a 6 MB cap and a 12 s timeout, and stores it as
  the album's cached cover. Failures are remembered negatively for 7 days.
* Online art is on by default (`SONCORE_ONLINE_ART=false` disables it).
  Playlist covers resolve their four tiles concurrently so the first render
  cannot serialise four network misses.

**Consequences.**

* 988/991 reference albums resolve; the remaining three are not in either
  catalogue (doujin/compilation releases), not a bug.
* No API keys are required for art. Last.fm's key (ADR-049) is used only for
  scrobbling, not for covers.
* The validation step can reject a correct match when the provider names the
  release very differently; the negative cache means it is retried weekly, not
  on every request.

---

## ADR-049 — Last.fm scrobbling with a delivery queue

**Status:** Accepted (M4 follow-up)

**Context.** Users want their plays to reach Last.fm. Subsonic clients commonly
send both `scrobble` and a playback report for the same listen, and the Web UI
player sends reports too. Forwarding naively would double-scrobble.

**Decision.**

* `RecordScrobbleCounted` returns whether the play flipped from uncounted to
  counted (the existing merge logic). Only that transition enqueues a scrobble,
  so a listen is submitted once regardless of how many reports arrive.
* Plays are only scrobbled when at least half the track (or 240 s) was played;
  skips are never forwarded.
* Linking uses the Last.fm token flow. Because the callback is a cross-site
  redirect and the session cookie is `SameSite=Strict`, the token is stored in
  `scrobbler_auth_tokens` bound to the user and is single-use.
* The session key is sealed with the server secret (AES-GCM); the DB never
  holds it in plaintext.
* Scrobbles go through `scrobble_queue`: a worker drains due rows every minute,
  retries transient errors with exponential backoff (max 5), and drops
  permanent errors (bad session/key) without blocking playback.
* Credentials come from `SONCORE_LASTFM_API_KEY` / `SONCORE_LASTFM_SECRET`;
  the reference deployment reuses Navidrome's existing API account.
* **Callback mismatch fallback.** Last.fm ties the callback URL to the API
  account, and creating a new account now requires Last.fm Pro. A user can
  therefore paste the redirect URL (or just its `token=…`) into Connections,
  and `POST /api/scrobblers/lastfm/complete` finishes the exchange. This works
  with any existing key whose callback points at another host, provided that
  host does not consume the token first.

**Consequences.**

* Playback requests only do a queue insert; network failures cannot slow or
  break playback.
* Removing/rotating the Last.fm API key disables the feature cleanly; linked
  sessions stay in the DB but the UI reports it unconfigured.
* Now-playing updates are best-effort and never queued.

---

## ADR-050 — License: AGPL-3.0, with models kept out of the source

**Status:** Accepted

**Context.** The project is a self-hosted *server* whose value is the whole
system (analysis, discovery, UI). The realistic competitive risk is not someone
linking the code into an app; it is someone hosting a polished closed fork. The
CLAP weights are ~156 MB of third-party data (Apache-2.0, LAION via Xenova's
ONNX conversion), updated independently of the code.

**Decision.**

* Code is **AGPL-3.0-only**. Self-hosting and modification are unrestricted;
  offering a modified version over a network requires publishing its source.
  Charging for hosting/support remains allowed.
* The models are **not** committed or bundled. `make models` downloads a pinned
  HuggingFace revision and verifies SHA-256 into `data/models` (or
  `SONCORE_MODELS_DIR`). This avoids redistributing third-party weights, keeps
  the repository small, and makes model updates deliberate.
* Without models the server still works: analysis and the 22-d acoustic
  similarity are unaffected, and semantic features degrade gracefully.

**Consequences.**

* A fresh clone builds without network; embeddings require one explicit
  download step.
* Binary releases must carry the AGPL source offer. If models are ever shipped
  as a convenience, Apache-2.0 attribution is required and GitHub's 100 MB file
  limit forces a release asset or LFS.
* Before publishing binaries, add third-party notices (ONNX Runtime is MIT and
  is statically linked; Symphonia is MPL-2.0; SQLite is public domain).

---

## ADR-051 — Generated playlist ids survive deletion

**Status:** Accepted

**Context.** Recommendation keys are not permanent: a preset drops out when taste
ordering changes, a cluster is deduped for a refresh, `Fresh` needs enough
unplayed tracks, an anchor needs a tag threshold. When a key disappeared the
row and its playlist were deleted (correct — it must not keep being served),
but when the key returned it was saved with a **new random UUID**. Clients
import server playlists by id, so every return became another imported playlist
and the old copy stayed behind. Over a few taste changes a user saw several
"For You · …" copies, each a different temporal state.

**Decision.**

* `recommendation_playlist_ids (user_id, kind, key) → playlist_id` remembers the
  id independently of the recommendation row and the playlist. Deleting a
  generated playlist does **not** delete the mapping.
* `SaveRecommendation` resolves an id in this order: the existing row, the
  mapping, then a deterministic UUIDv5 (`soncore:recommendation:<user>:<kind>:<key>`).
  The mapping is written on every save, which also seeds the random ids of
  playlists created before this change.
* Playlists are still deleted when their key disappears: the client stops being
  served stale contents, and a later return updates the same imported playlist.

**Consequences.**

* A key can vanish and return indefinitely without creating a second playlist
  in Symfonium or any other client that keyed on the id.
* Copies already imported before this fix are not removed by the server; the
  user deletes those once.
* The mapping is bounded by the number of possible keys (clusters, tags,
  presets, fresh/rediscover/repeat) and cascades with the user.

---

## ADR-052 — Cluster names are stable slots, the description moves to the reason

**Status:** Accepted

**Context.** Symfonium's importer treats playlists as duplicates by **name**
(“skip an import when a local playlist already has the same name”), and the old
cluster namer was content-derived: `Driving Uptempo` → `Pop & K-Pop` →
`Hip-Hop & Pop` as taste moved. Each rename could be imported as a new
playlist while the previous name stayed behind; only the newest copy carried
`readonly`, because it was the only one still backed by the server's current
row. The user saw several temporal copies of the same mix.

**Decision.** Cluster playlists keep the slot name `For You · Mix 1..N` for as
long as the slot exists. The descriptive label (genre / artist / tag pair /
mood) and the artists the mix was built around move into the reason line, which
is free to change every refresh. Genre anchors and semantic presets keep their
tag/prompt names, which are already stable. Together with ADR-051's remembered
ids, a key can change contents, disappear and return without producing a new
playlist in a name-keyed client.

**Consequences.**

* Mix lists are less descriptive at a glance; the reason line carries the
  content ("K-Pop & Pop. Built around IVE and NMIXX…").
* Copies imported before this change are client-local and are not removed by
  the server; the user deletes them once.
* Clients that match by id are unaffected by the rename.

## ADR-053 — Opaque, D-Bus-safe ids instead of raw UUIDs

**Status:** accepted.

**Context.** Library ids were UUIDv5 strings, e.g.
`03686c18-d8d8-5bbf-8685-f6413e2b3d4b`. On Linux, Feishin registers one MPRIS
object per track and builds the path as `track/<song id>`. A D-Bus object path
element may only contain `[A-Za-z0-9_]` and must not begin with a digit, so a
hyphenated UUID (or any id starting with `0`–`9`) is illegal. dbus-broker then
drops the *whole* client connection ("sent a message with an invalid body"),
which takes Feishin's player and mpv control channel down with it: the UI shows
"playing" at 0:00 and no stream request ever reaches the server. Navidrome's
hyphen-free ids hid the bug until the user switched servers.

**Decision.** Keep the deterministic UUIDv5 derivation, but change its
*encoding*: every id is one kind letter plus the 32 hex digits of the UUID —
`t…` track, `a…` album, `r…` artist, `p…` playlist, `m…` mix, `i…` radio,
`c…` chat, `e…` playback event. Random ids use `db.NewID(prefix)`. Migration
`0014_client_safe_ids.sql` rewrites existing rows deterministically
(`'t' || replace(id,'-','')`), which is exactly what the scanner derives from
the same stable keys, so no library object is re-created, re-analysed or lost;
the vec0 indexes are copied to a temporary table and re-keyed, so embeddings
survive.

**Consequences.** Ids are 33 characters, ASCII-alphanumeric, letter-first, and
safe in D-Bus paths and URLs. Clients re-sync once because every id changes;
server-side state (stars, plays, playlists, bookmarks, saved mixes,
recommendations) is migrated, not reset. `db.IsSafeID` plus tests in
`internal/db`, `internal/scanner` and `internal/api/opensubsonic` pin the
contract. Any future id scheme must keep the property, not just determinism.

## ADR-054 — Container packaging and the release glibc baseline

**Status:** accepted.

**Context.** Soncore is designed as one binary plus SQLite, and systemd is the
primary deployment. A large share of self-hosted users run everything in
Docker/Podman and will not install a raw binary on the host, so the absence of
a Dockerfile was an adoption cliff. Separately, the release workflow used
`ubuntu-latest`, which moved to Ubuntu 26.04 (glibc 2.43), while the arm64 leg
stayed on 24.04 (glibc 2.39). The amd64 tarball therefore required a newer
glibc than most current distributions, and the two architectures silently
diverged.

**Decision.** Keep the single binary and systemd as the primary path, and ship
an optional container: a multi-stage `Dockerfile` that builds
`make build-embed` on Ubuntu 24.04 and runs it with ffmpeg, a non-root user,
`/music:ro` and `/data`, plus a minimal `compose.yml`. The image carries its
own libc, so the host's glibc does not matter. Pin both release legs to
Ubuntu 24.04 so the tarballs share a glibc 2.39 baseline, and fail the release
if any `GLIBC_*` symbol is newer.

**Consequences.** Tarballs run on Ubuntu 24.04+, Debian 13+, Fedora 40+ and
current rolling distributions; older hosts use the container or build from
source. The release workflow no longer drifts when
`ubuntu-latest` advances. The container build is slower than a tarball install
and is not the default. No registry image is published yet, so
`docker compose up --build` compiles locally; adding one is a packaging
decision for later, not an architectural change.

## ADR-055 — The acoustic map is a robust, labelled PCA view, not a metric map

**Status:** accepted.

**Context.** The first map divided each principal component by its largest
absolute value. One outlier track could squeeze the dense core into a sliver of
the canvas. Two thousand semi-transparent circles also overplotted into a
speckled blob, genre strings were hashed to unrelated hues, the selected panel
covered the map, and hover/neighbour behaviour used the embedding space even
when the map showed acoustic features. PCA-2 remains a lossy linear shadow of
an anisotropic 512-d embedding; it cannot promise that screen distance equals
sonic distance.

**Decision.** Keep PCA-2 as the deterministic, fast projection, but make the
view honest and legible:

* scale each axis to the 2nd–98th percentile and clamp outliers to the border;
* report PC1/PC2 explained variance and label each axis with its strongest
  analysed-feature correlation;
* cluster the full vectors with deterministic k-means and label regions by
  their dominant genre (disambiguated with a second genre or artist);
* render alpha-accumulated points with cluster hulls at low zoom, individual
  points and track labels at high zoom;
* request neighbours for the map's own vector space and draw seed→neighbour
  lines;
* use a side column on desktop and a compact card on phones, never an overlay;
* provide fit/focus, a full list fallback, keyboard pan/zoom/select, and a
  filter.

**Consequences.** The map no longer implies more precision than it has: the
variance figure and axis correlations are visible, and the copy says distance
is approximate. Cluster labels describe the dominant genre in a region, not
every track in it. Coordinates still move when the library changes, and PCA-2
still folds some local neighbourhoods together; seeded UMAP with persisted
`map_x`/`map_y` is the next step (BACKLOG B-10), not a reason to hide the
current map's limits.

---

## ADR-056 — Recommendations are clusters only; no library-wide shelves

**Status:** Accepted (supersedes ADR-044)

**Context.** Genre anchors and semantic presets were computed from the library,
not the listener. On a four-account install the generated `For You · Hip-Hop`,
`K-Pop`, `Pop` and `Metal` playlists contained the **same 30 tracks in the same
order** for every account (30/30 overlap), while the cluster mixes differed
(0–2/30 overlap). Each account still stored its own copy, so the drawer showed
four identical shelves, the reason line claimed they were "close to what you
listen to" for accounts with no plays, and a new user's recommendations were
indistinguishable from everybody else's.

**Decision.** Drop genre anchors and semantic presets from recommendation
generation. A user's generated set is now:

* 2–6 cluster playlists (taste-driven when there is history, library-shaped
  until there is);
* `Fresh Finds`, `Rediscover` and `On Repeat` when their evidence exists.

The CLAP text tower remains part of the vibe/prompt search; recommendations no
longer call it. Old `genre:*` and `preset:*` rows are deleted by the next
refresh, which also removes their playlists.

**Consequences.**

* No library-wide duplicate playlists across accounts.
* `For You` now means "built from this listener", not "a genre shelf".
* A brand-new account gets library-shaped clusters until five distinct plays
  arrive; there is no fake personal shelf in the meantime.
* If plain genre shelves are wanted later, they belong on a shared library
  surface, not in per-user recommendations.

---

## ADR-057 — Anchor-named clusters with an automatic count

**Status:** Accepted (supersedes ADR-052)

**Context.** ADR-052 froze cluster names as `For You · Mix 1..N` because
Symfonium treats playlists as duplicates by name; the descriptor moved into the
reason. That protected clients but made the drawer opaque: `Mix 1` says nothing
about the music, and the fixed count of three was unrelated to how much music
or history the account had. The owner asked for names anchored to something
recognisable (artist, genre, tempo) and for the server to choose how many
clusters the data supports.

**Decision.**

1. **Count from evidence.** With history, `k = clamp(round(sqrt(played/8)),
   2, 6)`; without it, the same formula over the analysed library. `Options.
   Clusters` still overrides. Choosing k from cluster quality (silhouette,
   intersection coherence) is BACKLOG B-16; this is a size heuristic, not a
   claim of optimality.
2. **Anchor name.** A taste cluster is named after the artist that supplies at
   least 40 % of its seed plays, provided that artist also appears in the final
   playlist. Otherwise the existing honest namer applies: genre ≥ 25 %, artist
   ≥ 20 %, a tag pair covering a quarter, then a tempo/energy label. Names are
   unique across the set.
3. **Freeze the name per slot.** `Refresh` keeps the name a key already has, so
   a content shift does not look like a new playlist in name-keyed clients.
   Rows still carrying the old `For You · Mix N` label are renamed once.

**Consequences.**

* The drawer reads `For You · Radiohead`, `For You · K-Pop & Pop`,
  `For You · Driving Uptempo` instead of numbered slots.
* Renaming from `Mix N` happens once; copies a client imported under the old
  name are client-local and must be deleted by the user.
* A frozen name can become a historical label if the cluster's contents move.
  This is accepted in exchange for not duplicating playlists every week.
* Changing k creates or retires slot keys (`cluster-1..k`), so playlists can
  appear or disappear when the listening volume crosses a threshold.

**Rejected: rename on every refresh.** It is the accurate label but each rename
can be imported as a new playlist; ADR-052 documented the temporal-copy mess.

**Rejected: keep three clusters.** The owner explicitly wants the count to
follow the data, and three disjoint regions were sometimes too coarse for a
1,900-track library.
