#!/bin/sh
# Fix ownership of a bind-mounted data directory, then drop privileges.
# When the container is started with an explicit user: (rootless Podman, or
# compose `user:`), skip the chown and run as that user.
set -eu

if [ "$(id -u)" = "0" ]; then
    data="${SONCORE_DATA_DIR:-/data}"
    mkdir -p "$data"
    # Only walk the tree when the top-level owner is wrong; a repeated
    # recursive chown on a large cover cache is wasted I/O on every start.
    if [ "$(stat -c %u "$data")" != "$(id -u soncore)" ]; then
        chown -R soncore:soncore "$data"
    fi
    exec gosu soncore "$@"
fi

exec "$@"
