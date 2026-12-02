# Soncore

[![CI](https://github.com/F1ammetta/soncore/actions/workflows/ci.yml/badge.svg)](https://github.com/F1ammetta/soncore/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/F1ammetta/soncore?sort=semver)](https://github.com/F1ammetta/soncore/releases)
[![License: AGPL-3.0](https://img.shields.io/badge/license-AGPL--3.0-blue.svg)](LICENSE)

**A self-hosted music server that actually listens.**

Soncore is a single-binary, OpenSubsonic-compatible music server. It analyses
every track on the machine that serves it — tempo, key, loudness, timbre and a
semantic audio embedding — then uses what you play to build similar-track radio
and playlists that maintain themselves. Works with Symfonium, Feishin and any
Subsonic client.

![Soncore home](docs/assets/home.jpg)

## Highlights

- **Local-first.** One binary, SQLite, no containers, no cloud, nothing leaves
  your network.
- **Sonic similarity.** CLAP embeddings plus hand-crafted DSP features, not just
  tags.
- **Playlists that keep themselves.** For You mixes, On Repeat, Fresh Finds,
  Rediscover, genre anchors and semantic presets — each with a reason, a cover,
  `readonly` and a `validUntil` hint.
- **Harmonic vibe mixing.** Describe a mood; preview the ordered set; publish it
  as a real Subsonic playlist with its own refresh cadence.
- **Analysis, not metadata.** BPM, Camelot key, LUFS, energy, brightness and
  vocal presence for every track, computed locally.
- **Synced lyrics.** Embedded tags, `.lrc` sidecars, LRCLIB, NetEase and QQ.
- **Multi-user.** Separate histories, recommendations and Last.fm scrobbling
  per account.
- **OpenSubsonic 1.16.1.** JSON and XML, token/legacy/API-key/basic auth.

## Install

Download a release binary (linux amd64/arm64) or build from source:

```bash
make build-embed   # Go + Rust + ONNX Runtime
make models        # optional CLAP weights, checksum-pinned
sudo install -m0755 bin/soncore /usr/local/bin/
```

Set `SONCORE_MUSIC_DIR`, `SONCORE_DATA_DIR` and `SONCORE_SECRET_KEY`, then run
it under systemd. Requirements: Linux, `ffmpeg`/`ffprobe`, Go 1.26+ (Rust for
the compute plane).

Full guide: [docs/INSTALL.md](docs/INSTALL.md). Environment reference:
[docs/CONFIGURATION.md](docs/CONFIGURATION.md).

## Clients

[Symfonium](https://symfonium.app) is the reference client; Feishin and any
Subsonic/OpenSubsonic client work. The Svelte UI is embedded in the binary, so
the browser is a first-class client too.

## Documentation

| | |
|---|---|
| [Install](docs/INSTALL.md) | build flavours, models, systemd, NGINX |
| [Configuration](docs/CONFIGURATION.md) | environment, secrets, Last.fm |
| [API](docs/API.md) | OpenSubsonic and `/api` surface |
| [Architecture](docs/ARCHITECTURE.md) | topology, analysis, discovery |
| [Development](docs/DEVELOPMENT.md) | milestones, verification, next steps |
| [Decisions](docs/DECISIONS.md) | architecture decision records |
| [Web UI](docs/WEBUI.md) | design and implemented pages |
| [Backlog](docs/BACKLOG.md) | deferred work |
| [PROJECT.md](PROJECT.md) | the complete project in one document |

## Status

M1–M4 are complete and running against a 1,931-track reference library, now
including the acoustic map. Remaining work is polish and the roadmap in
[docs/BACKLOG.md](docs/BACKLOG.md). Details:
[docs/DEVELOPMENT.md](docs/DEVELOPMENT.md).

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Commits are signed off under the DCO.

## License

AGPL-3.0. Self-host and modify freely; a modified network service must offer its
source. The CLAP weights are Apache-2.0 data, downloaded at install time rather
than bundled. Third-party notices: [THIRD_PARTY.md](THIRD_PARTY.md).

Website: <https://soncore.net>
