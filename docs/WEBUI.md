# Web UI design

**Status: implemented (MVP).** The backend and the Svelte app both exist:
`web/` builds into `internal/webui/dist` via `make web`. Implemented screens are
Vibe Home, Library, Smart Mixes + editor, Now Playing with synced lyrics, and
Telemetry. The acoustic map (`/explore`) is the main open item, along with
polish items noted in `docs/DEVELOPMENT.md`.

The goal is a first-party UI that makes Soncore's analysis legible — mood,
tempo, harmony, and lyrics — instead of a grid of album covers.

---

## 0. Current state (read this first)

The UI is now a working client, not a demo. What exists today:

* **Home** — a designed front door: greeting and analysis/scan status, a hero
  with a 16 px prompt field, always-available build action, a "Surprise me"
  prompt and removable mood chips, and a **Continue listening** card with
  artwork and progress. Shelves (`For You`, `Jump back in`, `Recently added`)
  share one card component with per-shelf loading, error and empty states; the
  preview is a compact panel (prompt, plain-language signals, Play/Save, eight
  tracks and "Show all") that survives navigation and is reflected in the URL.
* **Browse** — library tabs for tracks/albums/artists/genres/favourites with
  filter, sort, paging and a matching total; album, artist and track detail
  pages; similar tracks and an analysis panel with re-analysis.
* **Search** — `Cmd+K` / `/` modal and a full `/search?q=` page, grouped by
  tracks, albums and artists.
* **Acoustic map** (`/explore`) — a 2D projection of the active vector space
  (CLAP embeddings, acoustic fallback) with pan/zoom, colouring by genre,
  energy or key, a text filter, neighbour highlighting and a list view.
* **Playback** — one audio owner with queue editing (play next, add, reorder,
  remove, clear), server-persisted queue, media-session actions, retry on
  failure, mobile seek, keyboard transport.
* **Playlists** — list, create, rename, reorder, delete, custom cover upload,
  and the server-generated playlists with their reasons.
* **Smart mixes** — prompt preserved and editable in the editor, recompute,
  publish/unpublish, refresh cadence.
* **Telemetry and settings** — analysis/embedding coverage, scan status and
  trigger, playback history, quality selector, server version.
* **Lyrics** — the parser accepts the dialects real files use (`mm:ss`,
  `mm:ss.xx`, comma decimals, frame separators, `hh:mm:ss`, several stamps per
  line, enhanced word tags, BOM, and `[offset:…]`), plus `.srt`/`.vtt`
  sidecars. The waterfall prefers a synced result even when a plain local tag
  exists, rejects provider matches whose duration is far off, does not cache
  transient failures, and exposes a per-track timing nudge, text size, source
  label and a retry action. Highlighting runs from `requestAnimationFrame`
  (60 Hz) instead of `timeupdate` (~4 Hz), pauses while the listener scrolls,
  and offers "jump to current line".
* **Accessibility** — AA contrast, visible focus rings, `aria-current`,
  dialog semantics with focus trap and Escape, live region for track changes,
  skip link, labelled controls.
* **Mobile** — bottom navigation (Home, Library, Search, Map, Playlists, More),
  a More sheet for Smart Mixes, Now Playing, Telemetry, Settings and admin
  Users/Connections, full dock with seek, 44 px targets, safe-area
  padding. The shell is exactly one viewport tall; the height comes from the
  live `window.innerHeight` (`--app-height`) because some tablet browsers ignore
  `dvh`, which used to collapse the shell and push the dock to the end of the
  page instead of pinning it. The dock is a compact two-row player below `lg`
  and a three-zone player above it, and it never scrolls with the content.

Still roadmap (tracked in `docs/BACKLOG.md` and the list at the end of this
document): waveform/spectrum visualisers, gapless playback, offline PWA shell,
and precompressed assets.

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
the lyrics view and acoustic map lazily imported. (The map is a small canvas
component; it ships in the main chunk today.) The "40–60 KB" figure in the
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
| `/` | Vibe Home — prompt bar with chips, preview, For You, jump-back-in (from play history), recently added |
| `/library` | Tracks / albums / artists / genres / favourites, with search, sort, filters and paging |
| `/search?q=` | Full results page; `Cmd+K` or `/` opens the modal anywhere |
| `/albums/:id` | Cover, metadata, play/enqueue, track list |
| `/artists/:id` | Albums and top songs |
| `/tracks/:id` | Metadata, analysis (features, similarity components, neighbours), lyrics, re-analyse |
| `/playlists`, `/playlists/:id` | List, create, rename, reorder, remove, delete, custom cover |
| `/mixes`, `/mixes/:id` | Prompt and filters, recompute, publish/unpublish, refresh cadence |
| `/now-playing` | Full-screen: cover, ambient aura, scrubber, transport, star, queue, synced lyrics |
| `/stats` | Library and listening counters, analysis coverage, scan status, history |
| `/settings` | Scan trigger, coverage, quality, server version |
| `/users` | Admin: accounts, create/reset/enable |
| `/connections` | Last.fm linking |
| `/explore` | Acoustic map: 2D projection, pan/zoom, colour modes, filter, neighbours, list view |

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

* Shuffle: one mode today (**random**); the acoustic-shuffle mode remains a
  roadmap item because it needs a server-side neighbour walk per transition.
* Prev / Play / Next; Next triggers skip telemetry when < 25 % played.
* Repeat off / all / one.
* Scrubber: elapsed/total in tabular-nums, buffered range, click/drag seek
  (available on phones too) mapped to an HTTP Range request on `/rest/stream`.
* Keyboard: `Space`, `←/→` (5 s), `Shift+←/→` (30 s), `M`, `S`.

### Right zone — context

* **Instant Sonic Radio** (✦) is roadmap; similar tracks are reachable from a
  track page today (`getSimilarSongs2`).
* Lyrics toggle: split view on desktop, full screen on mobile.
* Queue drawer: upcoming tracks with reorder, remove and clear; the mix editor
  shows per-transition key/tempo deltas.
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
| 9 | Acoustic map projection | **Done** — `internal/explore` (power iteration) + `/api/explore` + canvas UI |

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

**Shipped:** `internal/explore` does a deterministic PCA-2 with robust
2nd–98th-percentile scaling, reports explained variance, labels each axis with
the descriptor it correlates with, and clusters the full vectors with k-means.
The canvas draws alpha-accumulated points at low zoom, with a label and colour
dot for every cluster and hull outlines on the largest few (drawing every hull
turns the embedding view into crossing lines). High zoom shows individual
points and track labels; seed→neighbour lines use the map's own space, and a
full list fallback remains. The panel is a column on
desktop and a compact card on phones; it never covers the map.

PCA-2 is still a lossy shadow of an anisotropic 512-d space. Seeded UMAP,
precomputed coordinates and projection versioning are tracked as B-10.

### Known UI debt (not scheduled)

The app is functional and consistent, but the desktop sidebar still reads as a
flat list of eleven equal links. It works; it does not yet have the visual
hierarchy of a mature music client.

Not scheduled yet:

- group the sidebar (library / discovery / system), strengthen the active state
  and spacing, and reduce icon/label noise;
- move rarely used admin links behind a secondary section;
- decide whether the 56 px rail is the right compact mode or whether the mobile
  More sheet should also exist as a desktop overflow;
- a broader visual pass on density, type scale and empty states.

This is design work, not a correctness bug. The mobile More sheet and the map
labels were landed first because they unblocked navigation and comprehension.

A first-party mobile client could solve the client-side playlist discovery
problem, but it would fragment the client ecosystem, duplicate Symfonium, and
lock users into our client to get server-only features. It is not planned; see
[CLIENT-QUIRKS.md](CLIENT-QUIRKS.md#why-not-build-our-own-client) and BACKLOG
B-12.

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
4. **Acoustic map** is a lossy PCA-2 view: explained variance is shown so it
   does not overclaim, but local neighbourhoods can still fold together.
   Seeded UMAP is the next projection upgrade (B-10).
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
7. ~~Acoustic map~~ (done: `/api/explore` + `/explore`).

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

* **Vibe Home** — hero prompt with mood chips and a continue-listening card;
  ordered preview with plain-language signals, Play/Save, eight tracks and
  "Show all"; For You cards labelled with their descriptor and kind, ordered
  fresh → rediscover → on repeat → genre → semantic → cluster, with one-click
  play; "Jump back in" resume cards with artwork and progress; recently added
  albums. Each shelf loads, fails and empties independently.
* **Library** — tracks with acoustic badges and row actions, albums, artists,
  genres and favourites; text filter, sort (title/artist/album/newest/plays/
  duration), favourites toggle and "load more" paging with a true total.
* **Search** — modal and page; tracks, albums and artists; keyboard navigation.
* **Album / artist / track** — detail pages with play, queue, favourite,
  similar tracks, analysis components and re-analysis.
* **Playlists** — create, rename, reorder (move up/down), remove, delete, and
  custom cover upload/reset. Generated playlists are read-only and explain why.
* **Smart Mixes** — the prompt is visible and editable, so a saved prompt mix
  keeps regenerating through the hybrid retriever; recompute, publish,
  unpublish, refresh interval and delete.
* **Now Playing** — immersive cover with ambient colour, a preview-and-commit
  scrubber with buffered range and Home/End, 44 px transport, favourite, mix
  from artist, analysis, add-to-queue, volume and stream quality, "playing
  from" and "next up", and synced lyrics with click-to-seek, offset, text size,
  source, retry, roving keyboard navigation and a user-scroll guard. The queue
  drawer and toasts are mounted on this route too.
* **Telemetry / Settings** — analysis and embedding coverage, scan status and
  trigger, playback history, most played, quality selector, server version.
* **Users / Connections** — accounts and Last.fm linking, unchanged.

Playback uses one `<audio>` element with `navigator.mediaSession`, scrobbling at
start and at 50 %/240 s, and a quality selector between direct play and Opus
transcode.
