# Installing Soncore

Soncore is one binary plus SQLite. NGINX (or any TLS terminator) is optional but
recommended; the process itself should stay on loopback.

## Requirements

- Linux (amd64 or arm64), Go 1.26+ to build
- Binaries built from this tree target glibc 2.39+ (Ubuntu 24.04+, Debian
  13+). They link glibc and libstdc++ dynamically, while ONNX Runtime is
  static. If a downloaded binary asks for a newer glibc, build from source or
  use the container.
- `gcc`/`cgo` (the Rust compute plane is linked through cgo)
- `ffmpeg` and `ffprobe` at runtime
- Rust stable only when building the compute plane
- Optional: Node 20+ to rebuild the embedded UI

## Quick start from source

```bash
make build              # Go + DSP stub; works without Rust
export SONCORE_MUSIC_DIR=/srv/music
export SONCORE_DATA_DIR=/var/lib/soncore
export SONCORE_ADMIN_USER=admin
export SONCORE_ADMIN_PASSWORD='change-me'
./bin/soncore
```

The server binds `127.0.0.1:4533`. On first start it creates the schema, the
admin user (Argon2id hash + sealed plaintext for Subsonic token auth),
`data/secret.key` if `SONCORE_SECRET_KEY` is unset, and begins scanning.

Verify with token auth:

```bash
SALT=abcdef
TOKEN=$(printf 'change-me%s' "$SALT" | md5sum | cut -d' ' -f1)
curl -s "http://127.0.0.1:4533/rest/ping?u=admin&s=$SALT&t=$TOKEN&f=json"
curl -s "http://127.0.0.1:4533/rest/getArtists?u=admin&s=$SALT&t=$TOKEN&f=json"
```

## Build flavours

```bash
make build          # pure Go, DSP stub
make build-dsp      # Rust staticlib + Go with -tags soncore_dsp
make build-embed    # build-dsp plus CLAP embeddings (downloads ONNX Runtime once)
make test           # go test ./... (no Rust needed)
make test-dsp       # tagged tests
make rust-test      # cargo test
make web            # Svelte UI -> internal/webui/dist (Node)
make check          # vet + Go tests + Rust tests
```

`go build ./...` and `go test ./...` work without Rust: `internal/dsp` has a
`!soncore_dsp` stub; the cgo binding is compiled only with `-tags soncore_dsp`.

## Optional CLAP models

Embeddings are opt-in at build and runtime. `make build-embed` links ONNX
Runtime statically (no `.so`); the weights are **not** bundled:

```bash
make models          # pinned HuggingFace revision, SHA-256 verified
```

Then set (the script prints these):

```bash
SONCORE_EMBED_MODEL=$PWD/data/models/clap-audio.onnx
SONCORE_EMBED_TEXT_MODEL=$PWD/data/models/clap-text.onnx
SONCORE_EMBED_TOKENIZER=$PWD/data/models/clap-tokenizer.json
```

34 MB audio tower, 121 MB text tower, 2 MB tokenizer, Apache-2.0, from
`Xenova/clap-htsat-unfused` (LAION CLAP). Without them analysis and acoustic
similarity still work; semantic search and prompt mixes degrade gracefully.

## Docker / Podman

The multi-arch image is published to GitHub Container Registry for linux/amd64
and linux/arm64. systemd + the tarball remains the primary path; the container
is the pull-and-run option for Docker/Podman homelabs.

```bash
docker pull ghcr.io/f1ammetta/soncore:latest
```

Tags: `latest` follows releases, `edge` follows `main`, and releases also
publish `vX.Y.Z` and `X.Y.Z`. Set `SONCORE_VERSION` in `.env` to pin one.

```bash
cp deploy/docker.env.example .env
$EDITOR .env                      # SONCORE_MUSIC_PATH, SONCORE_ADMIN_PASSWORD
docker compose pull && docker compose up -d
```

`compose.yml` mounts the library at `/music` read-only and the database at
`/data`, publishes the port on `4533`, and runs the process as an unprivileged
user. The image is built by the `Container` workflow on Ubuntu 24.04 and carries
its own libc, so it runs on hosts older than the release binaries' 2.39
baseline. To build from source instead, uncomment the `build:` block in
`compose.yml` and run `docker compose up -d --build`; that compiles Go, Rust and
ONNX Runtime locally, so give it a few minutes.

`make models` writes the CLAP weights to `./data/models`, which is inside the
`/data` volume, so uncommenting these variables is enough:

```yaml
    environment:
      SONCORE_EMBED_MODEL: /data/models/clap-audio.onnx
      SONCORE_EMBED_TEXT_MODEL: /data/models/clap-text.onnx
      SONCORE_EMBED_TOKENIZER: /data/models/clap-tokenizer.json
```

To keep the weights outside the data volume, mount a read-only
`${SONCORE_MODEL_PATH:-./models}:/models` instead and point the variables at
`/models/...`.

The container sets `SONCORE_BIND_ADDR=0.0.0.0:4533`. Set
`SONCORE_TRUST_PROXY=true` when it sits behind NGINX or Traefik.

If a tarball fails with `version 'GLIBC_2.39' not found` (or a newer version),
the host is older than that binary's baseline: use the container, or run
`make build-embed` on the host so the binary is built against its own glibc.

## systemd + NGINX

```bash
install -m 0755 bin/soncore /usr/local/bin/soncore
install -d -o soncore -g soncore /var/lib/soncore
install -m 0644 deploy/soncore.service /etc/systemd/system/
install -m 0640 deploy/soncore.env.example /etc/soncore/soncore.env
systemctl daemon-reload && systemctl enable --now soncore
```

The intended topology is Soncore on `127.0.0.1:4533`, NGINX terminating TLS
with response buffering disabled for audio, `/srv/music` read-only and
`/var/lib/soncore` writable. See `deploy/` for the unit and vhost.

## Source layout

```
cmd/soncore/                 entrypoint, bootstrap, shutdown
internal/analyzer/           DSP worker pool, backfill, skip handling
internal/api/opensubsonic/   envelope, routing, handlers, session API
internal/artwork/            cover extraction, resizing, playlist collages
internal/auth/               token/legacy/API-key/basic, Argon2id, AES-GCM, JWT
internal/config/             environment and secret-key resolution
internal/db/                 SQLite, migrations, queries, sqlite-vec
internal/dsp/                cgo binding (build-tagged) + stub
internal/lyrics/             waterfall + LRC parsing
internal/scanner/            walker, tags, ffprobe, worker pipeline
rust/soncore_dsp/            synchronous DSP/ML compute crate
deploy/                      systemd unit, env example, NGINX config
Dockerfile, compose.yml      container build (same binary, Ubuntu 24.04 base)
docs/                        architecture, decisions, development log
```
