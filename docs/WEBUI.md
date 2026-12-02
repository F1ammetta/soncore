# Web UI design

**Status: implemented (MVP).** The backend and the Svelte app both exist:
`web/` builds into `internal/webui/dist` via `make web`. Implemented screens are
Vibe Home, Library, Smart Mixes + editor, Now Playing with synced lyrics, and
Telemetry. The acoustic map (`/explore`) is the main open item, along with
polish items noted in `docs/DEVELOPMENT.md`.

The goal is a first-party UI that makes Soncore's analysis legible — mood,
tempo, harmony, and lyrics — instead of a grid of album covers.

---

## 1. Stack decision: Svelte 5 + Tailwind, embedded in the Go binary

**Decision:** Svelte 5 (Runes) + TypeScript + Vite + Tailwind CSS v4, compiled
to static assets and embedded with `//go:embed`. No WebAssembly, no Leptos.

| Concern | Leptos (Rust/WASM) | Svelte 5 + embed.FS |
|---|---|---|
| Incremental rebuild | 30–90 s (cargo + wasm-bindgen) | sub-second HMR |
| Backend/type sharing | `#[server]` shines with Axum | n/a — but our API is OpenSubsonic JSON, already spec'd |
| Browser APIs | `web-sys` bindings, borrow-checker friction around audio/canvas | native DOM, `<audio>`, Web Audio, `navigator.mediaSession` |
| Payload | WASM runtime + app | small JS/CSS bundle |
| Production runtime | still none (WASM is static) | still none (static files) |
| Debugging | Rust panic → WASM stack | browser devtools as usual |

The decisive argument: **Leptos's biggest advantage is end-to-end Rust type
sharing with an Axum backend, which we do not have.** We have a Go server and a
JSON protocol that clients already consume. Paying WASM rebuild times and
`web-sys` friction for zero server-side type sharing is a bad trade, especially
on a machine where we want iteration to be instant.

This is recorded as ADR-031.

### Delivery

```
web/                     SvelteKit/Vite project (source)
web/dist/                build output (gitignored)
internal/webui/dist/     or web/dist embedded via go:embed all:dist
```

* `//go:embed all:dist` in a Go package, served from memory.
* **Routing order matters**: `/rest/*`, `/api/*`, `/healthz`, and `/cover/*`
  must be registered *before* the SPA fallback, otherwise the fallback swallows
  API calls. The fallback returns `index.html` for any unmatched `GET`, and 404
  for unmatched non-GET.
* Static assets get content-hashed filenames from Vite → serve with
  `Cache-Control: public, max-age=31536000, immutable`.
* `index.html` gets `no-cache` (it references hashed assets).
* Precompress at build time (`.br`, `.gz`) and serve with
  `Content-Encoding`; no runtime compression cost on the N150.
* Long-lived audio responses already stream through `/rest/stream`; the SPA
  never proxies audio itself.
* **No Node.js in production.** Vite is a build-time dependency only. Document a
  `make web` target that produces `dist/`, and keep `make build` working when
  `dist/` is absent (ship a tiny placeholder page or return 404 with a clear
  message).

### Bundle budget

Target, not a promise: **≤ 150 KB gzipped JS + CSS** for the initial route, with
the lyrics view and acoustic map lazily imported. The "40–60 KB" figure in the
original brief is unrealistic once Svelte runtime, router, and Tailwind output
are included; measure it in CI and fail the build if the budget is exceeded.

---

## 2. Visual direction — "Atmospheric Precision"

Positioning: Symfonium's dense Material ergonomics, Feishin's clean desktop
layout, NetEase's lyric-and-cover emotional centre — without SaaS/Spotify
clutter.

### Palette

| Token | Value | Use |
|---|---|---|
| `--surface-0` | `#0d1117` | page background |
| `--surface-1` | `#131720` | cards, dock, drawers |
| `--surface-2` | `#161b22` | elevated/hover |
| `--accent` | `#2dd4bf` | primary teal |
| `--accent-muted` | derived | secondary actions |
| `--ambient-primary` | extracted | radial glow behind now-playing |
| `--ambient-muted` | extracted | inactive tab/dock tint |

Harmonises with Catppuccin Mocha / Teal without importing a full palette.

### Ambient colour extraction

* Sample the current cover art on a small `<canvas>` (10×10 is enough) rather
  than shipping a colour-quantisation library. `colorthief` is acceptable if the
  sampler proves flat.
* Derive a **muted** and a **vibrant** swatch; clamp saturation/lightness so text
  contrast never drops below WCAG AA.
* Write them to CSS custom properties (`--ambient-primary`, `--ambient-muted`) so
  every component reacts without prop drilling.
* Respect `prefers-reduced-motion`: disable glow animation and cross-fades.
* Cache extracted palettes per cover-art ID in memory (not localStorage) to
  avoid re-sampling on every track change.

### Acoustic telemetry as UI

BPM, Camelot key, LUFS, codec, bit depth and sample rate are **design
elements**, not hidden properties:

* Track rows: `FLAC · 8A · 122` in a monospace, tabular-nums pill.
* Player dock: `FLAC · 8A · 122 BPM`.
* Now playing: `FLAC · 940 kbps · 8A · 118 BPM` next to the cover.
* Formats: `500 kbps` style for lossy, `24-bit / 96 kHz` for lossless.

This data exists today in `track_audio_features` and `tracks`, but **is not
exposed by any endpoint yet**. M4 must add it (see §7).

### Motion

* 120–200 ms transitions; no bouncy easing.
* Waveform/spectrum visualisers: `requestAnimationFrame` + Canvas, paused when
  the tab is hidden or the element is off-screen (`IntersectionObserver`).
* No parallax, no autoplay video, no infinite shimmer loaders.

### Responsiveness

| Breakpoint | Layout |
|---|---|
| ≥ 1280 px | 3 panes: sidebar (220 px) + stage + right drawer |
| 768–1279 px | sidebar collapses to icons; drawer becomes overlay |
| < 768 px | PWA: bottom nav + floating mini-player, dock expands on tap |

---

## 3. Information architecture

| Route | Purpose |
|---|---|
| `/` | Vibe Home — prompt bar, Smart Mix cards, sonic seeds, jump-back-in |
| `/explore` | Library grids **and** 2D acoustic map (toggle) |
| `/artists/:id`, `/albums/:id`, `/tracks` | Conventional browse |
| `/mixes/:id` | Smart Mix editor (weights, ranges, transition preview) |
| `/playlists/:id` | Playlist view + reorder |
| `/now-playing` | Immersive full-screen: cover, ambient aura, synced lyrics |
| `/stats` | Completion leaderboards, skip analysis, indexer/analysis queue |
| `/users` | Admin: account list, create users, reset passwords, enable/disable |
| `/search` | Full-screen search (also `Cmd+K` modal) |
| `/settings` | Server URL, transcode quality, theme, lyrics language |

`/` must not be a wall of "recently added". Recent items are a compact shelf
below the fold; discovery is the hero.

---

## 4. Shell and persistent dock

```
+---------------------------------------------------------------------------------------------------+
| [Sidebar 220px]   | [Top bar: search (Cmd+K) | vibe prompt | scan/analysis status]                |
|                   |-------------------------------------------------------------------------------|
|  ● Vibe Home      |                                                                               |
|  ● Acoustic Map   |                            MAIN VIEWPORT STAGE                                |
|  ● Library        |                 (scrollable: mixes, tables, lyrics, editor)                   |
|    - Artists      |                                                                               |
|    - Albums       |                                                                               |
|    - Tracks       |                                                                               |
|  ● Smart Mixes    |                                                                               |
|  ● Playlists      |                                                                               |
|  ● Telemetry      |                                                                               |
+---------------------------------------------------------------------------------------------------+
|                                 PERSISTENT BOTTOM PLAYBACK DOCK                                   |
| [LEFT: identity 28%]        [CENTER: transport 44%]          [RIGHT: context 28%]                 |
|  ┌────┐ Title [FLAC]         [Shuffle][Prev][PLAY][Next][Repeat]  [Lyrics][Queue]                 |
|  │Art │ Artist · ♡           1:24 ────────●──────── 4:12           [Sonic Radio]                  |
|  └────┘ [8A · 122 BPM]      waveform / buffered range              [Vol ──●──] [⤢]                |
+---------------------------------------------------------------------------------------------------+
```

### Left zone — identity

* 56×56 cover; click opens `/now-playing`.
* Title/artist links; truncate with ellipsis, hover marquee only on overflow.
* `♡` → optimistic `star`/`unstar`, revert on failure.
* Telemetry pill: codec · Camelot · BPM.

### Centre zone — transport

* Shuffle: two modes — **acoustic** (sonic neighbours) and **pure random**.
* Prev / Play / Next; Next triggers skip telemetry when < 25 % played.
* Repeat off / all / one.
* Scrubber: elapsed/total in tabular-nums, buffered range, click/drag seek mapped
  to an HTTP Range request on `/rest/stream`.
* Keyboard: `Space`, `←/→` (5 s), `Shift+←/→` (30 s), `M`, `S`.

### Right zone — context

* **Instant Sonic Radio** (✦): appends ~20 harmonically matched tracks via
  `getSimilarSongs2` (or `getSonicSimilarTracks` when scores are needed).
* Lyrics toggle: split view on desktop, full screen on mobile.
* Queue drawer: upcoming tracks with a transition badge between entries
  (`Smooth key match`, `+2 BPM`, `Tempo ramp`, `Key clash`).
* Volume: logarithmic slider, mute.
* Quality selector: Direct Play / Opus 160k / Opus 96k — maps to
  `stream?format=opus&maxBitRate=160|96`, and the effect is visible immediately
  on the next track (no silent reload of the current one).

---

## 5. Audio engine contract

`src/lib/player.svelte.ts` — a singleton reactive store wrapping
`HTMLAudioElement`.

**Required behaviour**

1. **Single source of truth** for: current track, queue, index, `currentTime`,
   buffered ranges, duration, volume, repeat, shuffle.
2. **Gapless next track**: preload the next `src` in a second `<audio>` element
   and swap on `ended`. *Known limitation:* file-boundary gapless with dual
   elements is approximate; MP3 encoder delay/padding remains audible unless the
   server serves gapless-aware containers. Document it rather than promising
   perfection.
3. **`navigator.mediaSession`**: metadata (title/artist/album/artwork), and
   handlers for play/pause/prev/next/seek. This is what makes lock-screen,
   Bluetooth headset, and hardware media keys work.
4. **Scrobbling** (`/rest/scrobble`): `submission=false` once playback starts;
   `submission=true` at 50 % or 240 s, whichever comes first, and only once per
   play.
5. **`reportPlayback`** telemetry: on pause, skip, and end, with `played_ms`,
   `completion_ratio`, and `was_skipped`. Skip = `< 25 %` played. This feeds
   `/stats` and M4's behaviour-aware radio.
6. **Failure handling**: a 404/500 on `stream` must surface a retry affordance,
   not a silent spinner. Fall back from transcoded to direct play once.
7. **No service worker caching of audio** (browsers handle Range poorly); cache
   only the app shell.

---

## 6. Vibe prompt: what it must not pretend to be

The hero omnibar (`POST /api/vibe/query`) is the most tempting place to
over-promise. Constraints:

* **No external LLM by default.** The server must work offline and must not
  ship user listening data to a third party without explicit opt-in.
* v1 parsing is a **deterministic extractor** over the prompt:
  * known artist names (fuzzy match against `artists.search_text`),
  * mood/tempo keywords mapped to `energy`/`bpm` ranges,
  * "like X" / seed artists mapped to `seed_artist_ids`,
  * explicit `bpm:120-130` style tokens if present.
* The result is a **`smart_mixes` row** (the schema already has
  `prompt_text`, `seed_artist_ids`, `include_artist_ids`, `energy_min/max`,
  `bpm_min/max`, `diversity_factor`), not runtime magic.
* If parsing yields nothing, the UI must say so and offer chips instead of
  inventing a mix.
* A local model (e.g. small ONNX embedding of the prompt) is a later option, and
  must stay optional.

---

## 7. Backend work M4 requires

Nothing below exists yet. Listed in dependency order.

| # | Item | State |
|---|---|---|
| 1 | Static asset serving + SPA fallback | **Done** — `internal/webui`, mounted after the API |
| 2 | `/api/*` auth middleware | **Done** — JWT cookie + JSON-only mutations |
| 3 | Telemetry exposure | **Done** on `/api/*`; OpenSubsonic extension still backlog (B-3) |
| 4 | Smart mix CRUD | **Done** — `/api/mixes` |
| 5 | Mix generation | **Done** — MMR + harmonic/energy ordering (`internal/mix`) |
| 6 | `/api/vibe/query` | **Done** — deterministic parser, reports `applied`/`unmatched` |
| 7 | `/api/stats` | **Done** — counters, completion leaderboard, skip rate |
| 8 | Queue/transition preview | **Done** — `keyRelation` + `bpmDelta` on every mix step |
| 9 | Acoustic map projection | **Open** — needs PCA/UMAP over embeddings server-side |

Note on item 2: the implemented CSRF defence is `SameSite=Strict` plus a
required `Content-Type: application/json` on mutations, not a custom header —
a cross-site form cannot send that content type without a preflight.

### Acoustic map: decide, don't hand-wave

Projecting 512-d CLAP vectors to 2D **in the browser** on every load is not
viable for large libraries. Options:

* **Precompute server-side** (preferred): a deterministic PCA (cheap, exact) or
  UMAP (better clustering, needs a fixed seed) pass at analysis time, stored as
  `map_x`/`map_y` columns. The UI then renders a scatter from one query.
* Serve a reduced vector set and let the client do PCA — simpler to update, worse
  on mobile.
* Do nothing until embeddings exist: with hand-crafted 22-dim vectors, a map is
  not meaningful.

Decision deferred to M3 completion; the doc records that "lasso a cluster" is a
rendering problem over precomputed coordinates, not a client-side ML problem.

---

## 8. Non-functional requirements

* **Accessibility**: full keyboard transport, visible focus rings, lyric
  click-to-seek reachable by keyboard, `aria-live` for track changes only (not
  for every second). Colour choices must pass contrast after ambient extraction.
* **Performance**: first paint < 1 s on LAN; no layout shift when cover art
  loads (fixed aspect boxes); waveform generation off the main thread.
* **Offline/PWA**: app shell cached; explicitly **not** an offline audio player
  (Symfonium already owns that niche).
* **Security**: no external CDNs, no inline scripts (CSP-friendly), JWT cookie
  `HttpOnly` + `SameSite=Lax`, all state-changing API calls require a custom
  header.
* **No telemetry to third parties.** Ever.

---

## 9. Risks / open questions

1. **Bundle size** vs the "40–60 KB" claim — measure before promising.
2. **Gapless** with dual `<audio>` is approximate; true gapless needs Web Audio
   scheduling, which complicates seeking.
3. **Vibe prompt expectations**: users will type natural language and expect
   understanding. A keyword extractor will disappoint unless the UI frames it as
   filters.
4. **Acoustic map** is only honest once embeddings exist; with 22 hand-crafted
   dims the clusters are dominated by loudness.
5. **Analysis coverage**: the UI must render tracks without features (no BPM/key
   pill) without looking broken.
6. **`/stats` accuracy** depends on clients reporting; Symfonium may scrobble
   differently from the first-party UI.

---

## 10. Build plan (when it starts)

1. `web/` scaffold (Svelte 5 + TS + Vite + Tailwind v4), `make web`.
2. Go: embed + SPA fallback + auth middleware + cache headers; test route
   precedence explicitly (`/rest/*` must never return `index.html`).
3. Player store + dock; verify scrobble/reportPlayback against a real server.
4. Now Playing + lyrics (data already exists).
5. Library/Explore grids.
6. Mix builder + vibe prompt (blocked on M4 backend).
7. Acoustic map (blocked on embeddings + projection).

Each step must keep `make build` working without Node installed.

---

## 11. Explicit non-goals

* A tag editor.
* Offline audio caching (Symfonium's job).
* Social features, comments, feeds.
* Podcast/radio/video UI.
* Client-side audio analysis.
* Server-side rendering — this is a local-network PWA, not an SEO surface.

---

## 12. Implemented pages

* **Vibe Home** — prompt bar with chips, mix preview showing what the parser
  applied, save-as-mix, a **For You** shelf of self-updating playlists, and a
  "jump back in" shelf.
* **Library** — tracks with BPM/key/quality badges, plus album and artist views.
* **Smart Mixes** — list, create and edit (diversity / energy / BPM) with a
  regenerated track list and per-transition key and tempo deltas. **Publish to
  Subsonic** turns a mix into a real playlist, with a refresh cadence.
* **Now Playing** — immersive cover, ambient colour from the artwork, acoustic
  metadata, time-synced lyrics with click-to-seek.
* **Telemetry** — library coverage, recent plays with completion and skip,
  completion leaderboard, skip rate.
* **For You** — up to ten generated playlists with covers and a one-line reason
  each; On Repeat, skip vetoes and star boosts.
* **Connections** — link an account to Last.fm; plays are queued, retried and
  submitted once.
* **Users** (admin) — create accounts for the web app and Symfonium, generate or
  reset passwords, toggle admin/disabled. Each account has its own history and
  recommendations; new accounts get playlists within seconds.

Playback uses one `<audio>` element with `navigator.mediaSession`, scrobbling at
start and at 50 %/240 s, and a quality selector between direct play and Opus
transcode.
