# syntax=docker/dockerfile:1.7

# Soncore container image.
#
# The image builds the same binary as `make build-embed` inside Ubuntu 24.04,
# the same glibc baseline as the release binaries. The image carries its own
# libc, so it runs on any Docker/Podman host. systemd + the tarball stay the
# primary path; this exists for container-only homelabs.

FROM ubuntu:24.04 AS build

ARG GO_VERSION=1.26.0
ARG VERSION=dev

ENV DEBIAN_FRONTEND=noninteractive

RUN apt-get update && apt-get install -y --no-install-recommends \
        build-essential \
        ca-certificates \
        curl \
        git \
        libsqlite3-dev \
        libssl-dev \
        pkg-config \
    && rm -rf /var/lib/apt/lists/*

RUN curl -fsSL "https://go.dev/dl/go${GO_VERSION}.linux-$(dpkg --print-architecture).tar.gz" \
        | tar -xz -C /usr/local
ENV PATH="/usr/local/go/bin:/root/.cargo/bin:${PATH}"

RUN curl -fsSL https://sh.rustup.rs \
        | sh -s -- -y --profile minimal --default-toolchain stable

WORKDIR /src

# Cache the Go module download separately from the source tree.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN make build-embed VERSION="${VERSION}"


FROM ubuntu:24.04

ENV DEBIAN_FRONTEND=noninteractive

RUN apt-get update && apt-get install -y --no-install-recommends \
        ca-certificates \
        curl \
        ffmpeg \
        gosu \
        libstdc++6 \
    && rm -rf /var/lib/apt/lists/* \
    && useradd --uid 10001 --user-group --home-dir /data \
        --shell /usr/sbin/nologin soncore

COPY docker/entrypoint.sh /usr/local/bin/entrypoint.sh
COPY --from=build /src/bin/soncore /usr/local/bin/soncore
RUN chmod 0755 /usr/local/bin/entrypoint.sh /usr/local/bin/soncore

ENV SONCORE_BIND_ADDR=0.0.0.0:4533 \
    SONCORE_MUSIC_DIR=/music \
    SONCORE_DATA_DIR=/data \
    SONCORE_LOG_LEVEL=info

EXPOSE 4533
VOLUME ["/music", "/data"]

HEALTHCHECK --interval=30s --timeout=5s --start-period=30s --retries=3 \
    CMD curl -fsS http://127.0.0.1:4533/healthz || exit 1

ENTRYPOINT ["/usr/local/bin/entrypoint.sh"]
CMD ["/usr/local/bin/soncore"]
