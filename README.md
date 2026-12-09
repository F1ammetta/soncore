# Soncore

[![CI](https://github.com/F1ammetta/soncore/actions/workflows/ci.yml/badge.svg)](https://github.com/F1ammetta/soncore/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/F1ammetta/soncore?sort=semver)](https://github.com/F1ammetta/soncore/releases)
[![Container](https://img.shields.io/badge/ghcr.io-soncore-2496ed?logo=docker&logoColor=white)](https://github.com/F1ammetta/soncore/pkgs/container/soncore)
[![License: AGPL-3.0](https://img.shields.io/badge/license-AGPL--3.0-blue.svg)](LICENSE)

**A self-hosted music server that actually listens.**

Soncore is a single-binary, OpenSubsonic-compatible music server. It analyses
every track on the machine that serves it — tempo, key, loudness, timbre and a
semantic audio embedding — then uses what you play to build similar-track radio
and playlists that maintain themselves. Works with Symfonium, Feishin and any
Subsonic client.

<p align="center">
  <img src="docs/assets/screens/home.jpg" alt="Soncore home: a prompt for what to hear, self-maintaining For You shelves, and a continue-listening card" width="100%">
</p>

## Highlights

- **Local-first.** One binary, SQLite, no cloud, nothing leaves your
  network. systemd is the primary path; a Dockerfile is included for
  container-only homelabs.
- **Sonic similarity.** CLAP embeddings plus hand-crafted DSP features, not just
  tags.
- **Playlists that keep themselves.** Two to six anchor-named For You mixes,
  On Repeat, Fresh Finds and Rediscover — each with a reason, a cover,
  `readonly` and a `validUntil` hint.
- **Harmonic vibe mixing.** Describe a mood; preview the ordered set; publish it
  as a real Subsonic playlist with its own refresh cadence.
- **Analysis, not metadata.** BPM, Camelot key, LUFS, energy, brightness and
  vocal presence for every track, computed locally.
- **Synced lyrics.** Embedded tags, `.lrc` sidecars, LRCLIB, NetEase and QQ.
- **Multi-user.** Separate histories, recommendations and Last.fm scrobbling
  per account.
- **OpenSubsonic 1.16.1.** JSON and XML, token/legacy/API-key/basic auth.

## A look inside

<table>
  <tr>
    <td width="50%"><img src="docs/assets/screens/now-playing.jpg" alt="Now playing with synced lyrics" width="100%"></td>
    <td width="50%"><img src="docs/assets/screens/acoustic-map.jpg" alt="Acoustic map of the library with cluster regions, labels and explained variance" width="100%"></td>
  </tr>
  <tr>
    <td><img src="docs/assets/screens/smart-mix.jpg" alt="Smart mix editor with harmonic ordering and per-transition key and tempo" width="100%"></td>
    <td><img src="docs/assets/screens/track.jpg" alt="Track analysis: tempo, key, loudness, similarity components and nearest neighbours" width="100%"></td>
  </tr>
  <tr>
    <td><img src="docs/assets/screens/playlists.jpg" alt="Playlists with composed 2x2 covers" width="100%"></td>
    <td><img src="docs/assets/screens/library.jpg" alt="Library album grid" width="100%"></td>
  </tr>
</table>

<p align="center">
  <img src="docs/assets/screens/mobile-home.jpg" alt="Soncore on a phone: home" width="23%">
  &nbsp;
  <img src="docs/assets/screens/mobile-now-playing.jpg" alt="Soncore on a phone: now playing with lyrics" width="23%">
  &nbsp;
  <img src="docs/assets/screens/mobile-acoustic-map.jpg" alt="Soncore on a phone: acoustic map with cluster regions and labels" width="23%">
  &nbsp;
  <img src="docs/assets/screens/mobile-library.jpg" alt="Soncore on a phone: library" width="23%">
</p>

## Install

Download a release binary (linux amd64/arm64) or build from source:

```bash
make build-embed   # Go + Rust + ONNX Runtime
make models        # optional CLAP weights, checksum-pinned
sudo install -m0755 bin/soncore /usr/local/bin/
```

Or pull the multi-arch image (linux amd64/arm64), then run it with Compose:

```bash
docker pull ghcr.io/f1ammetta/soncore:latest

cp deploy/docker.env.example .env   # music path + first-start admin password
docker compose pull && docker compose up -d
```

`latest` follows releases; `edge` follows `main`; release tags such as `0.1.5`
are available too (`SONCORE_VERSION` in `.env`). The image carries its own libc,
so it also works on hosts older than the release baseline. To build from source,
uncomment the `build:` block in `compose.yml` and run `docker compose up -d --build`.

Set `SONCORE_MUSIC_DIR`, `SONCORE_DATA_DIR` and `SONCORE_SECRET_KEY`, then run
it under systemd. Requirements: Linux, `ffmpeg`/`ffprobe`, Go 1.26+ (Rust for
the compute plane). Binaries built from this tree target glibc 2.39 or newer
(Ubuntu 24.04+, Debian 13+). If a downloaded binary asks for a newer glibc,
use the container or build from source.

Full guide: [docs/INSTALL.md](docs/INSTALL.md). Environment reference:
[docs/CONFIGURATION.md](docs/CONFIGURATION.md).

### Importing your listening history

Recommendations start from the plays Soncore has seen, so a fresh install has
no taste to work with until it has listened for a while. A Last.fm export can
seed it:

```bash
soncore import lastfm --file recenttracks.csv --user alice --data /var/lib/soncore
```

Only plays whose title *and* artist match a track in the library are imported;
the rest are reported, not guessed at, because the recommenders must never be
taught a song you own under someone else's name. The import is idempotent
(re-running the same file adds nothing) and reversible (`--undo` removes the
imported rows, leaving plays the server recorded itself). `--dry-run` prints the
match report without writing.

Generated playlists pick the history up on the next recommendation cycle, or
immediately from the web UI's refresh action.

## Clients

[Symfonium](https://symfonium.app) is the reference client; Feishin and any
Subsonic/OpenSubsonic client work. The Svelte UI is embedded in the binary, so
the browser is a first-class client too.

### Known client quirks

Subsonic is pull-only: the server cannot push a “playlist created” event.
Existing playlists are rewritten in place, but a **new** playlist may not appear
in a client until that client refreshes its playlist list or restarts. This is
client-side behaviour (Symfonium included), not a server bug; the embedded web
UI shows new playlists immediately.

Opus, APE and WavPack files are indexed and streamed, but the current Rust
decoder does not analyse them, so they are absent from similarity and the
acoustic map until the ffmpeg fallback lands. Completion/skip telemetry also
depends on what the client reports. Details and workarounds:
[docs/CLIENT-QUIRKS.md](docs/CLIENT-QUIRKS.md).

## Documentation

| | |
|---|---|
| [Install](docs/INSTALL.md) | build flavours, models, Docker, systemd, NGINX |
| [Configuration](docs/CONFIGURATION.md) | environment, secrets, Last.fm |
| [API](docs/API.md) | OpenSubsonic and `/api` surface |
| [Architecture](docs/ARCHITECTURE.md) | topology, analysis, discovery |
| [Development](docs/DEVELOPMENT.md) | milestones, verification, next steps |
| [Decisions](docs/DECISIONS.md) | architecture decision records |
| [Web UI](docs/WEBUI.md) | design and implemented pages |
| [Client quirks](docs/CLIENT-QUIRKS.md) | playlist sync, formats, scrobbles |
| [Changelog](CHANGELOG.md) | release history and migration notes |
| [Backlog](docs/BACKLOG.md) | deferred work |
| [PROJECT.md](PROJECT.md) | the complete project in one document |

## Status

M1–M4 are complete and running against a 1,931-track reference library, now
including the acoustic map. Remaining work is polish and the roadmap in
[docs/BACKLOG.md](docs/BACKLOG.md). Details:
[docs/DEVELOPMENT.md](docs/DEVELOPMENT.md).

## Contributing

Day-to-day work lands on the `develop` integration branch; `main` is the
release branch. Short-lived topic branches are optional for isolated work;
`develop` is merged into `main` for a release or a coherent milestone. See
[CONTRIBUTING.md](CONTRIBUTING.md). Commits are signed off under the DCO.

## License

AGPL-3.0. Self-host and modify freely; a modified network service must offer its
source. The CLAP weights are Apache-2.0 data, downloaded at install time rather
than bundled. Third-party notices: [THIRD_PARTY.md](THIRD_PARTY.md).

Website: <https://soncore.net>
