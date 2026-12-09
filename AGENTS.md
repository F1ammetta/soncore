# AGENTS.md

Instructions for contributors working in this repository, including AI coding
agents. Read this before changing code. Deeper context:
[docs/ARCHITECTURE.md](docs/ARCHITECTURE.md),
[docs/DECISIONS.md](docs/DECISIONS.md),
[docs/DEVELOPMENT.md](docs/DEVELOPMENT.md).

## What this project is

Soncore is a single-binary, self-hosted OpenSubsonic music server. The Go
control plane owns HTTP, auth, SQLite, scanning, and orchestration. The Rust
compute plane is a staticlib linked via cgo that performs synchronous DSP/ML
kernels. Target hardware is a low-power Intel N150; streaming must never
stutter because of a scan or analysis.

**Current state: v0.3.0.** The OpenSubsonic control plane, Rust DSP + CLAP
embeddings, lyrics waterfall, similarity endpoints, mix engine, `/api/*`
session surface, acoustic map (`/explore`) and the embedded Svelte UI (`web/`)
are implemented and running against a 1,931-track reference library. Play
history, recommendations and the "recent/most played" album lists are per
account, and `soncore import lastfm` can seed history from an export. Remaining
work is the `smart_mixes` refresh loop plus the polish and backlog items in
`docs/DEVELOPMENT.md` and `docs/BACKLOG.md`.

## Golden rules

1. **One binary.** Do not add sidecars, daemons, message queues, or external
   services. SQLite is the database. A container is packaging around that
   binary (`Dockerfile`, `compose.yml`), not a second service.
2. **Go owns concurrency.** Rust functions are synchronous, blocking, and
   spawn no threads. Never introduce `tokio` or an async runtime in Rust.
3. **Every Rust allocation crossing the FFI boundary has an explicit free.**
   `soncore_analyze_track` → `soncore_free_analysis`, always in a `defer`.
4. **Panics never escape Rust.** Keep the `catch_unwind` boundary around every
   exported function. Keep `panic = "unwind"` in the release profile.
5. **`go build ./...` and `go test ./...` must pass without Rust installed.**
   The real binding stays behind `//go:build soncore_dsp`; the stub stays
   behind `//go:build !soncore_dsp`.
6. **Migrations are append-only.** Never edit an applied `.sql` file; add
   `000N_description.sql`.
7. **Do not break OpenSubsonic compatibility.** Symfonium is the reference
   client. JSON and XML must both work. Error responses are Subsonic
   envelopes, not bare HTTP errors.
8. **No new dependency without justification.** Record the decision in
   `docs/DECISIONS.md` (context, decision, consequences).
9. **Streaming defaults to direct play.** Only an explicit `format` parameter
   triggers ffmpeg. Keep `-vn` in every transcode.
10. **Deterministic, client-safe IDs.** Library ids are one kind letter plus
    the 32 hex digits of a UUIDv5 of a stable key (`t…` track, `a…` album,
    `r…` artist); playlists, mixes, radio and chat get `NewID(prefix)`. They
    must stay `[A-Za-z0-9_]` and never start with a digit: Linux clients embed
    them in D-Bus object paths (Feishin's MPRIS bridge), where a hyphenated
    UUID makes the bus broker drop the client's connection. Never reintroduce
    hyphens or a leading digit.

## Commands

```bash
# Go (works without Rust)
make build                 # -> bin/soncore (DSP stub)
make test                  # go test ./...
make vet
gofmt -w cmd internal

# Full binary with the compute plane linked
make build-dsp             # cargo build --release + go build -tags soncore_dsp
make build-embed           # + CLAP embeddings (downloads ONNX Runtime once)
make docker-build          # container image (Ubuntu 24.04 base)
make test-dsp              # go test -tags soncore_dsp ./...

# Rust
make rust-test             # cargo test
make rust-test-embed       # cargo test --features embed
cd rust/soncore_dsp && cargo fmt && cargo clippy --all-targets --features embed

# Everything
make check                 # vet + Go tests + Rust tests
make check-dsp             # Rust build + vet + tagged Go tests + Rust tests
```

Requirements: Go 1.26+, `gcc`/`cgo`, `ffmpeg`/`ffprobe`, Rust stable (1.100+
for the compute plane).

## Repository map

```
cmd/soncore/                 main: config, DB, bootstrap admin, wiring, shutdown
internal/config/             env parsing, secret-key resolution
internal/db/                 SQLite open/migrate, models, queries, playlists
internal/auth/               Subsonic token/legacy/API-key/basic, Argon2id, AES-GCM, JWT
internal/scanner/            walk, fast pass, tag/probe workers, single writer
internal/artwork/            cover extraction + ffmpeg resize cache
internal/api/opensubsonic/   route table, envelope, handlers, params, Web UI
internal/lyrics/             waterfall service, LRCLIB/NetEase/QQ, LRC parsing
internal/dsp/                cgo binding (build-tagged) + stub + no-cgo variant
internal/analyzer/           analysis worker pool, backfill, skip handling
internal/similar/            feature -> kNN vector projection (22 dims)
internal/mix/                MMR selection + harmonic/energy ordering
internal/webui/              embedded SPA assets + fallback handler
internal/webui/dist/         built UI (regenerate with `make web`)
rust/soncore_dsp/src/lib.rs  FFI surface + Camelot mapping
rust/soncore_dsp/src/decoder.rs  symphonia decode, LUFS, resampling
rust/soncore_dsp/src/dsp.rs  STFT, BPM, key, timbre features
rust/soncore_dsp/src/embed.rs  CLAP mel + ONNX inference (feature "embed")
rust/soncore_dsp/tests/      real-model embedding check (env-gated)
rust/soncore_dsp/include/    generated C header (cbindgen)
deploy/                      systemd unit, env example, NGINX config
Dockerfile, compose.yml      optional container build (Ubuntu 24.04 base)
docs/                        architecture, ADRs, development log, Web UI design
web/                         Svelte UI source (built into internal/webui/dist)
```

## Go conventions

* Standard library first; chi for routing; `database/sql` directly (no ORM).
* Wrap errors with context: `fmt.Errorf("doing thing: %w", err)`.
* Use `context.Context` for request/DB/scan work; respect cancellation.
* Log with `slog`, key/value pairs, no string concatenation.
* Keep handlers thin: parse params → call DB/domain → write envelope.
* New endpoints go in the appropriate `handlers_*.go` and must be registered in
  `Handler.routes` in `router.go`.
* Tests live next to the code (`*_test.go`). Add table-driven tests for SQL and
  param parsing edge cases.

## Rust conventions

* `crate-type = ["staticlib", "rlib"]`; do not change without updating the Go
  link flags.
* Export only `extern "C"` functions; keep the structs `#[repr(C)]`.
* Return errors as `ok = 0` + a NUL-terminated message, never by unwinding.
* No `unwrap()`/`expect()` on user-controlled input inside the FFI body;
  convert to an error result. `expect` is acceptable only for invariants you
  have just established (e.g. a buffer you initialised one line earlier).
* No global mutable state; no threads; no `tokio`.
* Keep analysis bounded: mono at 11,025 Hz, 600 s cap, streaming resampler.
* Add a unit test with a synthetic signal for every new feature.
* `cargo fmt` and `cargo clippy --all-targets` should be clean.

### FFI change checklist

When changing `SoncoreAnalysis`:

1. Update the struct in `rust/soncore_dsp/src/lib.rs`.
2. Rebuild (`cargo build --release`) so cbindgen regenerates
   `include/soncore_dsp.h`.
3. Update the mirrored Go struct in `internal/dsp`.
4. Update the DB column / persistence path if the field is stored.
5. Add a Rust test and, if practical, a Go round-trip test.

### cgo link flags

```go
// #cgo LDFLAGS: -L${SRCDIR}/../../rust/soncore_dsp/target/release -lsoncore_dsp -lm -ldl -lpthread
// #include "soncore_dsp.h"
import "C"
```

If the linker complains, try adding `-lunwind` or `-lgcc_s` before changing
anything else.

## Web API conventions

The first-party UI uses `/api/*` with a session cookie, not Subsonic auth.

* Every route except `POST /api/login` and `/api/logout` goes through
  `requireSession`; handlers read the user via `auth.ClaimsFrom(ctx)`.
* **Mutating requests must be `Content-Type: application/json`.** That, plus
  `SameSite=Strict` on the cookie, is the CSRF defence. Do not add a form-
  encoded mutation endpoint.
* `db.Track`, `db.Album` and `db.Artist` carry JSON tags because they are
  serialized on this surface. Keep the tags lowercase/camelCase; never rename
  one without updating the UI contract.
* Round analysis floats before returning them (`telemetryTrack` does): raw
  `82.7503890991211` BPM is noise in a payload rendered as badges.
* The SPA is mounted **last**. Any new route must be registered before it, and
  `TestSPADoesNotShadowAPI` must keep passing.
* Mix generation must stay deterministic (`internal/mix`): same pool + params
  = same track order. Ties break on track ID.
* **Prompts never become numeric filters.** `internal/vibe` fuses metadata,
  cluster centroids and CLAP text; numbers only order the result. Any proposal
  of the form "map word X to bpm > N" should be rejected — that is the bug
  ADR-039 removed.
* Lexical matching is word-boundary + stopworded; mood words ("night", "love")
  are blocked from metadata matching but still reach the semantic layer.
* **Publishing must regenerate through `mixSteps` too** (`refreshMix` does).
  A published playlist is a snapshot; writing it from another code path would
  make it diverge from the editor again.
* **Recommendations are materialised playlists, regenerated in place.** Keep
  the playlist id stable across refreshes; a new id every day would duplicate
  playlists in every client. Naming must use the tracks actually in the
  playlist, never the whole cluster.
* **Generated playlists are private to their owner.** `getPlaylist` must use
  `GetPlaylistFor` (ADR-056). Do not reintroduce a bare-id lookup: the reason
  line names artists the listener plays.
* **No library-wide recommendation shelves.** Genre anchors and CLAP presets
  were identical for every account; recommendations are clusters + Fresh /
  Rediscover / On Repeat only (ADR-056). Plain genre shelves belong on a shared
  library surface, not in `internal/recommend`.
* **Cluster names are anchors frozen per slot.** Renaming every refresh looks
  like a new playlist to Symfonium; `Refresh` keeps an existing name and only
  rewrites the old `For You · Mix N` form once (ADR-057).
* **Play counting is idempotent.** `RecordScrobble` merges reports within 30
  minutes and only moves counters when `counted` flips. Do not add a second
  code path that increments `play_count` directly.
* **Saved mixes with `prompt_text` must use `Handler.mixSteps`**, which routes
  them through the hybrid retriever. `generateMix` is only for prompt-less
  (seed-artist) mixes; using it for a prompt mix silently changes the songs
  between preview and save (regression-tested).

## Frontend conventions

Read [docs/WEBUI.md](docs/WEBUI.md) before touching anything web related. The
app lives in `web/`; `make web` builds it into `internal/webui/dist`.

Hard rules:

* **Stack is fixed:** Svelte 5 with Runes (`$state`, `$derived`, `$effect`),
  TypeScript, Vite, Tailwind CSS v4. No WebAssembly, no Leptos, no React.
* **Node is build-time only.** The server never runs Node. `make build` must
  work using whatever is already in `internal/webui/dist` (a placeholder ships
  in the repo).
* **Embedded assets need a rebuild.** Changing the UI means `make web` *and*
  `make build`; `go build` alone re-embeds the previous `dist/`.
* **Route precedence is load-bearing:** `/rest/*`, `/api/*`, `/healthz` are
  registered before the SPA fallback. Add a test that `/rest/ping` never returns
  `index.html`.
* **No external CDNs, no inline scripts, no third-party telemetry.** Everything
  ships in the binary; the UI must work on a LAN with no internet.
* **Content-hashed assets are immutable** (`max-age=31536000, immutable`);
  `index.html` is `no-cache`. Precompress at build time.
* **Bundle budget is enforced in CI** (initial route ≤ 150 KB gzipped). Measure,
  do not quote the brief's 40–60 KB figure.
* **Telemetry contract lives in the player store:** `submission=false` at start,
  `submission=true` at 50 % or 240 s once, `reportPlayback` on pause/skip/end,
  skip = `< 25 %`. Never fire scrobbles from components.
* **No client-side audio analysis** and no offline audio caching — those are
  Symfonium's job and the server's job respectively.
* Respect `prefers-reduced-motion`; ambient colour extraction must not break
  WCAG AA contrast.

## Database conventions

* WAL, `_foreign_keys=on`, `_busy_timeout=10000`, `_txlock=immediate`.
* All timestamps are Unix seconds UTC.
* Scanner writes go through the single writer; do not write from parse workers.
* Wrap multi-statement changes in `DB.InTx`.
* Add indexes for any new query predicate on a large table.
* Migrations are embedded and applied in filename order; keep them
  transactional and idempotent where possible.

## OpenSubsonic compatibility rules

* Default response format is JSON; honour `f=xml`.
* Never return bare HTTP errors for API calls; use the Subsonic error envelope.
* Omit empty optional arrays rather than emitting `<foo/>` wrappers.
* `bitRate` is kbps. `duration` is seconds in the API, milliseconds in the DB.
* `stream` with no `format` = direct play with Range/206. Explicit `format` =
  ffmpeg with `-vn`.
* Keep `getOpenSubsonicExtensions` unauthenticated.
* Validate changes against Symfonium behaviour, not just the spec.

## Testing and verification

* `go vet ./...` and `go test ./...` must be clean before finishing.
* Rust changes require `cargo test` and ideally `cargo clippy`.
* Anything touching scan/stream/analysis needs a real-library smoke test
  against `/srv/music` (1,931 audio files). Do not add large fixtures to the
  repo.
* Useful checks:
  * Range request returns `206` with exact byte count.
  * Unchanged rescan stays in the tens of milliseconds.
  * CJK search and `#` index bucket still work.
  * MP3 transcode size/bitrate matches the request (no embedded art).

## Documentation rules

Update the right document when behaviour changes:

| Change | Document |
|---|---|
| Whole-project overview (keep coherent) | `PROJECT.md` |
| User-visible feature/config/endpoint | `README.md` |
| Milestone progress, verification, next steps | `docs/DEVELOPMENT.md` |
| Architectural choice or trade-off | `docs/DECISIONS.md` (new ADR) |
| Runtime design, data flow, invariants | `docs/ARCHITECTURE.md` |
| Deferred ideas, designs, known gaps | `docs/BACKLOG.md` |
| Web UI design | `docs/WEBUI.md` |
| Client-side limitations and workarounds | `docs/CLIENT-QUIRKS.md` |
| Contributor/agent rules | this file |

Do not silently change an ADR; add a new one that supersedes it.

## Branching

`main` is the release branch. `develop` is the integration branch.

* Day-to-day work commits to `develop`; use a short-lived topic branch only
  for large or risky changes, then merge it back into `develop`.
* Keep `develop` within about one release or one week of `main`; merge `main`
  into `develop` after a release or hotfix.
* Merge `develop` into `main` for a release or coherent milestone, bump the
  version references on `main`, then tag from `main`.
* Hotfixes branch from `main`, merge to `main`, then merge `main` back into
  `develop`.
* Never tag `develop`; never force-push `main` or `develop`.
* Do not delete `develop` when merging it into `main`. GitHub deletes the head
  branch of a merged PR whenever the repository has "automatically delete head
  branches" enabled, regardless of what `gh pr merge` was told; that setting is
  off in this repository. If `develop` ever vanishes after a release PR, the
  local branch still has every commit: push it back before doing anything else.

## Current work queue

v0.3.0 is released. Next: the `smart_mixes` refresh loop, then the polish list
in `docs/DEVELOPMENT.md`. The Docker path (`Dockerfile`, `compose.yml`) is
maintained alongside systemd; it builds the same binary on an Ubuntu 24.04 base
and carries its own libc, so older hosts can run it.

Smaller follow-ups that are *not* blocking:

* ffmpeg decode fallback for Opus/APE/WavPack so analysis covers every format
  the scanner indexes.
* Expose BPM/key/timbre through an OpenSubsonic extension once there is a
  client-side consumer.
* Similarity quality work (whitening, score calibration) — see BACKLOG B-5.
* MERT embeddings and a model download helper — see BACKLOG B-7.
* A local model for the vibe prompt — see BACKLOG B-8.

## Known gotchas

* The repository is the source of truth. Do not rewrite published tags or
  history; releases are cut from `main` by `scripts/release.sh`.
* **Go 1.27's linker rejects the Rust thin-LTO archive** (`.llvmbc` section).
  CI and release builds pin Go 1.26; locally use
  `GOTOOLCHAIN=go1.26.0 make build-embed`, or rebuild the staticlib with
  `CARGO_PROFILE_RELEASE_LTO=false` for a non-LTO link.
* `ebur128` wants interleaved frames and ≤2 channels for our use; loudness is
  measured at the original sample rate.
* Symphonia's decode loop must treat `IoError(UnexpectedEof)` as end-of-stream
  and skip `DecodeError` packets.
* **symphonia 0.5 has no Opus decoder.** Decode failures for unsupported
  containers/codecs must be prefixed `unsupported:` so the analyzer records a
  skip row instead of retrying forever.
* A streaming linear resampler must advance `base` by the number of samples
  actually dropped, not jump to the next output position; otherwise chunk
  boundaries desynchronise the stream.
* **Plain lyrics need line entries.** OpenSubsonic clients render
  `synced=false` documents line by line; returning an empty `line` array hides
  the lyrics. `lyrics.normalize` handles this.
* **LRC is a family of dialects, not a format.** `ParseLRC` must keep accepting
  comma decimals, frame separators (`[00:12:34]` = 12.34 s), `hh:mm:ss`, several
  stamps per line, enhanced `<…>` word tags, a BOM and `[offset:…]`; `.srt` and
  `.vtt` sidecars parse too. A parser regression here silently dumps raw
  timestamps into the UI.
* **A synced source must win over a plain one.** The waterfall short-circuits
  only on synced local lyrics, keeps scanning providers for a synced result,
  and rejects provider matches whose duration is more than ~8 s off — a live
  version aligns at the start and drifts. Never negative-cache a transient
  provider failure; the retry action is `Service.Refresh`.
* **`Line.Start` must not be omitempty.** Zero is a valid time (the first line),
  and the UI cannot seek to a missing start.
* **Lyric highlighting reads `player.position` at 60 Hz** (rAF ticker), not
  `timeupdate`, and auto-scroll pauses while the listener scrolls the pane.
* Lyrics lookups must try cleaned title variants, otherwise tracks like
  `Song (Remix)` or `Song - Remastered` never match.
* Cover art for a given ID is treated as immutable; do not serve mutable
  content under an immutable ETag.
* The staleness trigger deletes `track_audio_features` when `file_mtime`
  changes. Do not "fix" a missing feature row by writing it without checking
  mtime, and do not drop the trigger without replacing the invariant.
* **vec0 has no UPSERT and no foreign keys.** Vector writes are DELETE+INSERT
  in one transaction; deletion is enforced by triggers.
* **The vector width lives in three places:** `db.VectorDim`,
  `similar.Dim`, and the `FLOAT[n]` in the migration. Changing it requires
  recreating the `vec0` table (it cannot be altered in place).
* **Bump `db.AnalyzerVersion` whenever a descriptor is added or its meaning
  changes.** Otherwise existing rows keep NULLs forever, because the backfill
  only looks for tracks with no row at all.
* **OpenSubsonic has no server push.** A newly generated playlist may not appear
  in a client until that client refreshes its playlist list or restarts;
  existing playlist contents are rewritten in place. This is client-side (see
  `docs/CLIENT-QUIRKS.md`). Do not churn playlist ids to force a refresh — it
  duplicates playlists and breaks bookmarks.
* **Ids are part of the API contract but not of the wire format.** They are
  prefixed and hyphen-free (see golden rule 10). A rescan derives the same id
  from the same file path, so never "fix" an id by hand: change the key, not
  the string.
* **A playlist cover can be a user image.** Stored under the artwork cache
  (`playlist-custom/<playlist id>`), and it replaces the composed collage. The
  upload route is the one place `/api` accepts a non-JSON mutation (`image/*`),
  which is safe because a browser cannot send that from a cross-site form.
  The published `coverArt` id is `pl-<playlist id>-<hash>` (the image hash, or
  the playlist fingerprint for a collage). Never publish the bare id: clients
  cache art by id and would keep showing a replaced cover forever. The bare id
  stays resolvable for clients that build it themselves and must revalidate
  (`max-age=0`); a hashed id is content-addressed and may be `immutable`.
  Changing a cover must also touch the playlist's `updated_at` so `changed`
  tells clients to re-sync.
* **`/rest` POST bodies are parsed once, in `dispatch`.** The OpenSubsonic
  `formPost` extension is advertised, so clients such as Feishin send every
  parameter (including `u`/`s`/`t` and `f`) in an urlencoded body. Auth,
  `requestValue` and the handlers read the merged `r.Form`; never go back to
  `r.URL.Query()` in a `/rest` path or POST clients silently become
  unauthenticated.
* **Clients validate payload fields, not just envelopes.** Songs need
  `artists`/`albumArtists`, `isVideo`, `discNumber`, `parent`; albums need
  `title`/`album` and a `song` array; `scanStatus` needs `folderCount`;
  `playQueue` needs `changed`/`changedBy`/`entry`; `getIndexes` needs `child`
  and `shortcut`. Empty lists must marshal as `[]`, not `null`. A missing
  method or field shows up as "failed to finish initialization", not as an
  error message.
* **`sqlite3` CLI cannot open the database** once `track_vectors` exists: the
  CLI lacks sqlite-vec. Inspect data through the API or a Go program that
  imports `internal/db`.
* The analyzer backfill keeps a `seen` set. Querying "until no rows" without it
  re-enqueues in-flight tracks (it queued 54 jobs for 20 tracks before the
  fix).
* **Embeddings are opt-in at build and runtime.** `--features embed` links ONNX
  Runtime statically (no `.so`); the model file is never bundled. Both the
  cargo feature and `SONCORE_EMBED_MODEL` must be present, otherwise the
  endpoints fall back to acoustic vectors.
* **`-lstdc++` is required in the cgo LDFLAGS** once embeddings are linked.
* **The ONNX session is not concurrent** (`Session::run` needs `&mut self`).
  The analyzer serialises inference with a mutex; do not call `Embed` from
  several goroutines.
* **The mel STFT must stay f64.** With f32 the noise floor lands at ~-53 dB and
  corrupts the top 8 mel bands. Any change to `embed.rs` needs re-diffing
  against the reference (see the mel tests).
