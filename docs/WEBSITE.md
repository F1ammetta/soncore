# Website content — soncore.net

**Status:** live at <https://soncore.net>. The implementation is the static page
in [`site/`](../site/): plain HTML/CSS, no JavaScript, no external requests, and
part of this repository (AGPL-3.0). `deploy/nginx-soncore.net.conf` is the
vhost; `site/README.md` has the deploy steps.

This is the source of truth for the public landing page. Copy is written to be
used as-is; anything in `[brackets]` is a decision or an asset still to make.

## 1. Positioning

**One-liner.** A self-hosted music server that actually listens.

**Elevator pitch.** Soncore is a single-binary OpenSubsonic server for your own
library. It analyses every track on the machine that serves it — tempo, key,
loudness, timbre and a semantic audio embedding — then uses what you play to
build playlists you did not have to think about. It speaks Subsonic, so
Symfonium, Feishin and every other client already work.

**Audience.** People with 1k–50k local tracks who run a home server (NUC, NAS,
Raspberry Pi class) and are tired of either a bare file browser or a stack of
containers.

**Problem.** A music server that doesn't understand the music gives you
alphabetical lists. Streaming services understand the music but don't have your
library, your files or your privacy. Navidrome is a great file server; it is not
a discovery engine.

**Promise.** One binary, no sidecars, no cloud, no GPU. Point it at a folder;
get a library that knows BPM and key, finds similar tracks, writes its own
playlists, and can explain why each one exists.

**Voice.** Plain, technical, calm. Short sentences. No "AI magic", no growth
hype. Concrete numbers over adjectives. British-neutral spelling.

## 2. Page structure

### 2.1 Nav

`Soncore` (logo) · Features · How it works · Compare · Docs · GitHub

### 2.2 Hero

> **Your library, finally understood.**
>
> One binary. SQLite. Your files. Soncore analyses every track on the machine
> that serves it, then turns what you actually play into mixes, similar-track
> radio and playlists that maintain themselves.

CTAs: `Get started` (docs) · `View on GitHub`
Under-CTA line: *OpenSubsonic · Symfonium-ready · Linux, amd64/arm64 · no
telemetry, no cloud.*

Hero visual: the Vibe Home screenshot with the For You shelf (covers visible).

### 2.3 "What it does" — three pillars

**Listens back.** Every play, skip, completion and star feeds the model. Skips
are a veto; stars are a signal; last night's listening matters more than last
season's.

**Understands sound.** CLAP embeddings and hand-crafted DSP features decide what
belongs next to what — even when the tags are missing, wrong or in another
language.

**Explains itself.** Every generated playlist carries a reason ("Because you
played IVE — this sits right next to it"), a cover made from its own albums, and
a refresh schedule you can see.

### 2.4 Feature grid (six cards)

1. **Sonic similarity** — nearest tracks, sonic paths and "more like this" from
   a 512-dimensional audio embedding, not from genre tags.
2. **Playlists that keep themselves** — For You clusters, On Repeat, Fresh
   Finds, Rediscover, genre anchors and semantic presets. Real Subsonic
   playlists, rewritten in place, 24 h / 6 h cadence, and early when you listen
   to something new.
3. **Smart mixes you can publish** — describe a vibe in words; get a harmonically
   ordered set; save it as a Subsonic playlist with a refresh cadence.
4. **Analysis, not metadata** — BPM, Camelot key, LUFS, energy, brightness and
   vocal presence for every track, computed locally, bounded so streaming never
   stutters.
5. **Lyrics without the cloud lock-in** — embedded tags, `.lrc` sidecars, then a
   waterfall of providers with a negative cache. Synced when available.
6. **A server, not a stack** — Go control plane, Rust compute plane, SQLite with
   `sqlite-vec`, embedded Svelte UI. One process to run, one file to back up.

### 2.5 How it works

> Two planes, one process.
>
> **Go** owns HTTP, auth, SQLite, scanning and scheduling. **Rust** owns
> synchronous, panic-contained DSP and ONNX inference, linked over a tiny C ABI.
> Audio is decoded once at 11 kHz mono, capped at ten minutes; analysis runs at a
> low priority so playback never waits on it.

Diagram: `Symfonium ──HTTP──▶ Go (routes, auth, SQLite) ──cgo──▶ Rust (STFT,
tempo, key, CLAP)`, with `SQLite + vec0` under Go.

Bullets:
- Single static binary, no Node at runtime, no message queue.
- Vectors in `sqlite-vec`; no separate vector database.
- Analysis is incremental: unchanged files are never re-analysed.
- Degrades gracefully: embeddings → acoustic features → tags.

### 2.6 Compare

| | Soncore | Navidrome | Streaming |
|---|---|---|---|
| Your files, your server | ✓ | ✓ | ✗ |
| Audio analysis (BPM/key/LUFS) | ✓ built in | via plugins | ✓ |
| Semantic similarity (audio + text) | ✓ local | ✗ | ✓ |
| Self-maintaining playlists | ✓ explained | ✗ | ✓ but opaque |
| One process, SQLite | ✓ | ✓ | n/a |
| Works offline / LAN-only | ✓ | ✓ | ✗ |
| Your data leaves the house | never | never | always |

Footnote: *Comparison is about shape, not quality. Navidrome is excellent at
being a Subsonic server; Soncore adds the discovery layer.*

### 2.7 Install

> One binary, one folder, one service.

```
# build (Go 1.26+; Rust only for the compute plane)
make build-dsp

# or with CLAP embeddings
make build-embed

# install and run
install -m755 bin/soncore /usr/local/bin/
systemctl enable --now soncore
```

Requirements: Linux, Go 1.26+ to build, `ffmpeg`/`ffprobe`, ~500 MB RSS with
embeddings. `SONCORE_MUSIC_DIR`, `SONCORE_DATA_DIR`, `SONCORE_SECRET_KEY`.
Full guide: `docs/` in the repository.

### 2.8 FAQ

- **Do I need a GPU?** No. Analysis is CPU-only and bounded (~1.2 s/track on an
  Intel N150).
- **Does it work with Symfonium?** It is the reference client. JSON and XML,
  token/legacy/API-key auth, real playlists.
- **Does it phone home?** No telemetry. Optional outbound calls: cover art
  (Deezer/iTunes), lyrics providers, Last.fm scrobbling — each switchable.
- **Can two people use it?** Yes, accounts have their own history, playlists
  and scrobbling. Shared taste playlists are on the backlog.
- **Docker?** Not the primary target; one binary plus systemd is the design.
- **Is it open source?** Yes — AGPL-3.0. Self-host and modify freely; a hosted
  modified version has to publish its changes.

### 2.9 Footer

Soncore · [GitHub] · [Docs] · [Changelog] · No cookies, no analytics.

## 3. Screenshots to capture

1. **Home** — prompt bar with a query typed, For You shelf with covers and
   reasons visible.
2. **Now Playing** — cover, ambient glow, synced lyrics.
3. **Playlist / mix** — transition badges (Camelot, BPM delta).
4. **Telemetry** — coverage numbers and recent plays with completion/skip.
5. **Users + Connections** — multiple accounts, Last.fm linked.
6. **Mobile (Symfonium)** — optional, but it sells the client story.

Use the reference library (≈1,900 tracks, mixed K-pop/J-pop/rock/metal), dark
theme, 1440px wide, PNG, no browser chrome.

## 4. Meta / SEO

- Title: `Soncore — a self-hosted music server that listens`
- Description: `Single-binary OpenSubsonic server with local audio analysis,
  semantic similarity and self-maintaining playlists. Works with Symfonium.`
- OG image: logo on `#0d1117`, 1200×630, with the one-liner.
- Keywords: self-hosted music server, OpenSubsonic, Navidrome alternative,
  Symfonium, audio analysis, music discovery, sqlite-vec.

## 5. Assets

- Logo: `assets/logo.png` wrapped by `assets/logo.svg`; `make logo` regenerates
  the app icons, the site assets and the OG image.
- Diagram: simple SVG, same palette (`#0d1117`, `#2dd4bf`, `#c9d1d9`).
- Screenshots as above.

## 6. Open decisions

1. **Scope of the public demo** — read-only instance vs screenshots only.
2. **Paid tier?** Not planned; state it explicitly if so.
3. **Screenshots** — the hero uses a CSS mock today; real captures can replace
   it without changing the layout.
