# Installing Soncore

Soncore is one binary plus SQLite. NGINX (or any TLS terminator) is optional but
recommended; the process itself should stay on loopback.

## Requirements

- Linux (amd64 or arm64), Go 1.26+ to build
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
docs/                        architecture, decisions, development log
```
