# Website content — soncore.net

**Status:** live at <https://soncore.net>. The implementation is the static page
in [`site/`](../site/): plain HTML/CSS, no JavaScript, no external requests, and
part of this repository (AGPL-3.0). `deploy/nginx-soncore.net.conf` is the
vhost; `site/README.md` has the deploy steps.

This is the source of truth for the public landing page. The page also ships
`robots.txt`, `sitemap.xml`, `llms.txt` and `llms-full.txt`; keep them in sync
when the copy changes.

## 1. Positioning

**One-liner.** A self-hosted music server that actually listens.

**Elevator pitch.** Soncore is a single-binary OpenSubsonic server for your own
library. It analyses every track on the machine that serves it — tempo, key,
loudness, timbre and a semantic audio embedding — then uses what you play to
build an acoustic map, similar-track radio and playlists you did not have to
think about. It speaks Subsonic, so Symfonium, Feishin and every other client
already work.

**Audience.** People with 1k–50k local tracks who run a home server (NUC, NAS,
Raspberry Pi class) and are tired of either a bare file browser or a stack of
containers required; a Dockerfile and compose.yml are offered for
container-only homelabs.

**Problem.** A music server that doesn't understand the music gives you
alphabetical lists. Streaming services understand the music but don't have your
library, your files or your privacy. Navidrome is a great file server; it is not
a discovery engine.

**Promise.** One binary, no sidecars, no cloud, no GPU. Point it at a folder;
get a library that knows BPM and key, finds similar tracks, writes its own
playlists, and can explain why each one exists.

**Voice.** Plain, technical, calm. Short sentences. No "AI magic", no growth
hype. Concrete numbers over adjectives. British-neutral spelling.

**Honesty.** Soncore replaces the discovery layer for music you already own; it
is not a catalogue and does not compete with a streaming subscription for music
you do not have. Navidrome is mature and minimal; say so.

## 2. Page structure

### 2.1 Nav

`Soncore` (logo) · Features · Screens · Why self-host · How it works · Compare ·
Install · FAQ · `GitHub`

### 2.2 Hero

> **Self-hosted music server.**
> **Your library, finally understood.**
>
> Soncore is a single-binary, OpenSubsonic music server and a discovery-first
> alternative to Navidrome. It analyses every track on the machine that serves
> it, then turns what you actually play into mixes, similar-track radio and
> playlists that maintain themselves — a self-hosted answer to the
> recommendation layer of Spotify, Tidal or Apple Music, for the library you
> own.

CTAs: `Download Soncore` (latest release) · `Install guide` (`#install`).
Facts row: License `AGPL-3.0` · Runtime `One binary · SQLite` · Clients
`Symfonium · Feishin · web app` · Platforms `Linux amd64 / arm64`.

Hero visual: a CSS mock of the For You / On Repeat / Fresh Finds shelves with
composed covers and reasons. It is decorative (`aria-hidden`).

### 2.3 Three pillars

**Listens back.** Every play, skip, completion and star feeds the model. Skips
are a veto; stars are a signal; last night's listening matters more than last
season's.

**Understands sound.** CLAP embeddings and hand-crafted DSP features decide what
belongs next to what — even when the tags are missing, wrong or in another
language.

**Explains itself.** Every generated playlist carries a reason ("Because you
played IVE — this sits right next to it"), a cover made from its own albums, and
a refresh schedule you can see.

### 2.4 Feature grid (eight cards)

1. **Sonic similarity** — nearest tracks, sonic paths and "more like this" from
   a 512-dimensional audio embedding, not from genre tags.
2. **Playlists that keep themselves** — For You clusters, On Repeat, Fresh
   Finds, Rediscover, genre anchors and semantic presets. Real Subsonic
   playlists, rewritten in place.
3. **Analysis, not metadata** — BPM, Camelot key, LUFS, energy, brightness and
   vocal presence for every track, computed locally, bounded so streaming never
   stutters.
4. **A map of your library** — a lossy 2D view of the embedding space; cluster
   regions, explained variance, zoomable points, and a track's nearest
   neighbours as a constellation instead of a list.
5. **Smart mixes you can publish** — describe a vibe in words, get a
   harmonically ordered set, save it as a Subsonic playlist with a refresh
   cadence.
6. **Lyrics without lock-in** — embedded tags, `.lrc`, `.srt` and `.vtt`
   sidecars, then LRCLIB, NetEase and QQ, with a timing nudge when a provider's
   version drifts.
7. **One process to run** — Go control plane, Rust compute plane, SQLite with
   `sqlite-vec`, embedded Svelte web app. One file to back up.
8. **A real web app, not a stub** — browse, search, playlists, queue, the
   acoustic map, lyrics and telemetry, with desktop and phone layouts, embedded
   in the binary.

### 2.5 Screens

Three lazy-loaded, real captures sit between the feature grid and the
"Why self-host" section: Now Playing, the acoustic map, and the smart mix
editor. They are the proof that the browser client exists; the hero mock stays
CSS so the first paint remains tiny.

### 2.6 Why self-host

Two cards:

- **A self-hosted alternative to streaming subscriptions.** A subscription's
  recommendations, radio, lyrics and playlists for the music you already own,
  with no monthly fee, no catalogue to license and nothing to upload. It is not
  a replacement for a catalogue you do not own.
- **A Navidrome alternative with a discovery layer.** Navidrome is excellent and
  mature; Soncore targets the part after the server: analysis, CLAP embeddings,
  the acoustic map, self-maintaining playlists and synced lyrics, still over
  OpenSubsonic in one binary.

Footnote: self-hosting means owning the files, the database and the
recommendations. Soncore never asks for an account and never sends listening
data anywhere.

### 2.7 How it works

> Two planes, one process.

Diagram: `Symfonium ──HTTPS──▶ Go (routes · auth · SQLite · scan) ──cgo──▶ Rust
(STFT · tempo · key · CLAP)`, with `SQLite + vec0` under Go.

Bullets:
- Single static binary. No Node at runtime, no message queue.
- Vectors in `sqlite-vec`; no separate vector database.
- Analysis is incremental: unchanged files are never re-analysed.
- Degrades gracefully: embeddings → acoustic features → tags.

### 2.8 Compare

| | Soncore | Navidrome | Streaming |
|---|---|---|---|
| Your files, your server | ✓ | ✓ | ✗ |
| Cost | free, AGPL-3.0 | free, GPL-3.0 | monthly |
| Audio analysis (BPM/key/LUFS) | built in | plugins | ✓ |
| Semantic similarity (audio + text) | local | ✗ | ✓ |
| Acoustic map of the library | ✓ | ✗ | ✗ |
| Self-maintaining playlists | explained | ✗ | opaque |
| Synced lyrics | ✓ | ✓ | ✓ |
| One process, SQLite | ✓ | ✓ | n/a |
| Works offline / LAN-only | ✓ | ✓ | ✗ |
| Your data leaves the house | never | never | always |

Footnote: *Comparison is about shape, not quality. Navidrome is excellent at
being a Subsonic server; Soncore adds the discovery layer. A streaming service
is the right choice for a catalogue you do not own.*

### 2.9 Install

> One binary, one folder.

```sh
# container image (amd64/arm64), with the compose file from the repo
git clone https://github.com/F1ammetta/soncore
cd soncore
cp deploy/docker.env.example .env
# set SONCORE_MUSIC_PATH and SONCORE_ADMIN_PASSWORD in .env
docker compose pull && docker compose up -d

# binary + systemd: docs/INSTALL.md
```

The binary/systemd path (build with `make build-embed`, install the unit, set
`SONCORE_MUSIC_DIR`) is in
[docs/INSTALL.md](https://github.com/F1ammetta/soncore/blob/main/docs/INSTALL.md).

Requirements: Linux amd64/arm64, `ffmpeg`/`ffprobe`, ~500 MB RSS with
embeddings. Release binaries target glibc 2.39+; if a downloaded binary asks
for a newer glibc, the container or a source build covers that host.

### 2.10 FAQ

1. **What is Soncore?** — the one-paragraph definition.
2. **Is Soncore a good alternative to Navidrome?** — honest split: mature/minimal
   vs discovery layer.
3. **Can Soncore replace Spotify, Tidal or Apple Music?** — replaces the
   discovery layer for owned music, no catalogue.
4. **Which clients work with Soncore?** — Symfonium reference, Feishin, Amperfy,
   Supersonic, embedded web app.
5. **Do I need a GPU, cloud account or external database?** — no; CPU-only,
   SQLite + `sqlite-vec`.
6. **What are the requirements?** — Linux, ffmpeg; Go/Rust only to build; CLAP
   optional.
7. **Does Soncore work with multiple users?** — yes, separate history and
   recommendations.
8. **Does Soncore phone home?** — no telemetry; three optional outbound
   features.
9. **Which audio formats are supported?** — FLAC, MP3, AAC/M4A, Ogg Vorbis, WAV,
   AIFF, WavPack, APE; Opus indexed/streamed but not analysed.
10. **Is Soncore open source?** — AGPL-3.0; model weights Apache-2.0, not
    bundled.
11. **How do I install Soncore?** — release tarball or `make build-embed`,
    systemd unit, web app or Symfonium.

The FAQ answers are duplicated verbatim in the `FAQPage` JSON-LD. If an answer
changes, change it in both places.

### 2.11 Footer

Soncore · GitHub · Docs · Releases · AGPL-3.0 · *No cookies. No ads.*

## 3. SEO and discovery

- **Title:** `Soncore — self-hosted music server & Navidrome alternative`
- **Description:** A single-binary, self-hosted OpenSubsonic music server with
  local audio analysis, sonic similarity and playlists that maintain themselves.
  AGPL-3.0, no cloud.
- **Canonical:** `https://soncore.net/`
- **Structured data:** `WebSite`, `Organization`, `SoftwareApplication` and
  `FAQPage` in one `@graph`, with `codeRepository`, `downloadUrl`, `license`,
  `featureList` and `offers` (free).
- **Open Graph / Twitter:** `summary_large_image`, 1200×630 PNG, alt text.
- **Keywords in prose, not stuffing:** self-hosted music server, Navidrome
  alternative, OpenSubsonic, Subsonic, Sonic, Symfonium, music discovery,
  Spotify/Tidal/Apple Music alternative (always qualified as "for music you
  own").
- **Crawl files:** `robots.txt` allows search and AI agents explicitly;
  `sitemap.xml` lists the apex; `llms.txt` / `llms-full.txt` give assistants a
  clean summary and the full copy.

## 4. Assets

- Logo: `assets/logo.png` wrapped by `assets/logo.svg`; `make logo` regenerates
  the app icons, the site assets and the OG image.
- OG image: `assets/og.png`, 1200×630, logo on `#0d1117` with the one-liner.
- Diagram: CSS nodes, same palette (`#0d1117`, `#2dd4bf`, `#c9d1d9`).
- Screenshots: `site/assets/screens/` holds three 1280×800 JPEGs (Now Playing,
  acoustic map, smart mix), lazy-loaded below the fold. The header/footer logo
  is `icon-48.png`; the 512 master is not published.

## 5. Open decisions

1. **Scope of the public demo** — read-only instance vs screenshots only.
2. **Paid tier?** Not planned; state it explicitly if so.
3. **Screenshots on the landing page** — shipped; the hero remains a CSS mock
   so the first paint stays small.
