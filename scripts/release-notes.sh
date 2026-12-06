#!/usr/bin/env bash
# Prints the CHANGELOG section for a version (v0.2.0 or 0.2.0).
# Empty output means the release should fall back to GitHub's generated notes.
set -euo pipefail

version="${1#v}"
if [ -z "$version" ]; then
    echo "usage: scripts/release-notes.sh <x.y.z>" >&2
    exit 2
fi

root="$(git rev-parse --show-toplevel)"
changelog="$root/CHANGELOG.md"
[ -f "$changelog" ] || exit 1

awk -v v="$version" '
    index($0, "## [" v "]") == 1 { on = 1; next }
    on && /^## / { exit }
    on { print }
' "$changelog" | sed '/./,$!d'
