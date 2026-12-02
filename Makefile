# Soncore — build orchestration.
#
# Two build flavours:
#   make build       pure Go + DSP stub (works without Rust; tests, dev, CI)
#   make build-dsp   Rust staticlib + Go linked with -tags soncore_dsp
#
# See docs/DEVELOPMENT.md and AGENTS.md.

BIN      := bin/soncore
GO       ?= go
CARGO    ?= cargo
RUST_DIR := rust/soncore_dsp
GO_SRCS  := $(shell find cmd internal -name '*.go' 2>/dev/null)
SQL_SRCS := $(shell find internal/db/migrations -name '*.sql' 2>/dev/null)
WEB_DIST := $(shell find internal/webui/dist -type f 2>/dev/null)
# Local builds report the nearest release tag (with -dirty when the tree has
# uncommitted changes). The release workflow overrides it with the exact tag,
# so a `--version`/serverVersion never claims 0.1.0 while running 0.1.2.
VERSION  ?= $(patsubst v%,%,$(shell git describe --tags --abbrev=0 2>/dev/null || echo 0.0.0-dev))$(shell git diff --quiet 2>/dev/null || echo -dirty)
LDFLAGS  := -s -w -X soncore/internal/config.Version=$(VERSION)

.PHONY: all build build-dsp build-embed dsp dsp-embed rust rust-test rust-test-embed test test-dsp vet fmt check check-dsp logo models notices bundle-check release web docker-build run clean

all: build

build: $(BIN)

$(BIN): $(GO_SRCS) $(SQL_SRCS) $(WEB_DIST) go.mod
	@mkdir -p bin
	$(GO) build -trimpath -ldflags "$(LDFLAGS) -X main.buildFeatures=stub" -o $(BIN) ./cmd/soncore

# Rust staticlib + Go binary with the real compute plane linked.
build-dsp: dsp
	@mkdir -p bin
	$(GO) build -tags soncore_dsp -trimpath -ldflags "$(LDFLAGS) -X main.buildFeatures=dsp" -o $(BIN) ./cmd/soncore

# Adds CLAP embeddings. Requires network on first build: `ort` downloads ONNX
# Runtime (statically linked, no runtime .so). The model itself is not bundled —
# point SONCORE_EMBED_MODEL at a CLAP audio-tower ONNX file.
build-embed: dsp-embed
	@mkdir -p bin
	$(GO) build -tags soncore_dsp -trimpath -ldflags "$(LDFLAGS) -X main.buildFeatures=dsp+embed" -o $(BIN) ./cmd/soncore

dsp-embed:
	$(CARGO) build --release --features embed --manifest-path $(RUST_DIR)/Cargo.toml
	@ls -lh $(RUST_DIR)/target/release/libsoncore_dsp.a

dsp rust:
	$(CARGO) build --release --manifest-path $(RUST_DIR)/Cargo.toml
	@ls -lh $(RUST_DIR)/target/release/libsoncore_dsp.a

rust-test:
	$(CARGO) test --manifest-path $(RUST_DIR)/Cargo.toml

rust-test-embed:
	$(CARGO) test --features embed --manifest-path $(RUST_DIR)/Cargo.toml

test:
	$(GO) test ./...

test-dsp:
	$(GO) test -tags soncore_dsp ./...

vet:
	$(GO) vet ./...

fmt:
	gofmt -w cmd internal

# Default CI target: everything that needs no Rust.
check: vet test rust-test

# Full check once the compute plane is built.
check-dsp: dsp vet test-dsp rust-test

# Fails if the embedded UI exceeds its gzipped payload budget.
bundle-check:
	@scripts/check-bundle.sh internal/webui/dist

# Cuts a release tag; the GitHub Release workflow builds the binaries.
release:
	@scripts/release.sh $(VERSION)

# Collects third-party licence texts for a binary release.
notices:
	@scripts/gen-notices.sh

# Downloads the optional CLAP models (Apache-2.0, ~156 MB) into ./data/models,
# pinned and checksum-verified. Not bundled with the source.
models:
	@scripts/fetch-models.sh

# Regenerates the favicon/PWA icons from assets/logo.svg. Drop a new logo
# there and run this (or `make web`).
logo:
	@scripts/gen-icons.sh

# Builds the Svelte UI into the embedded asset directory. Requires Node at
# build time only; the server never needs it.
web: logo
	@test -d web || { echo "web/ is missing"; exit 1; }
	@if [ ! -d web/node_modules ]; then (cd web && npm ci); fi
	cd web && npm run build
	@rm -rf internal/webui/dist
	@cp -r web/dist internal/webui/dist
	@echo "embedded UI rebuilt; now run 'make build'"

docker-build:
	docker build --build-arg VERSION=$(VERSION) -t soncore:$(VERSION) .

run: build
	./$(BIN)

clean:
	rm -rf bin
	$(CARGO) clean --manifest-path $(RUST_DIR)/Cargo.toml
