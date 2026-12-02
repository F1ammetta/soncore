#!/usr/bin/env bash
# Cuts a release: tags main and lets the Release workflow build and publish.
set -euo pipefail

version="${1:-}"
if [ -z "$version" ]; then
  echo "usage: scripts/release.sh <x.y.z>" >&2
  exit 2
fi
if ! printf '%s' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$'; then
  echo "invalid version: $version (expected x.y.z)" >&2
  exit 2
fi

cd "$(git rev-parse --show-toplevel)"
if [ -n "$(git status --porcelain)" ]; then
  echo "working tree is not clean" >&2
  exit 1
fi
if [ "$(git branch --show-current)" != "main" ]; then
  echo "release from main" >&2
  exit 1
fi

git fetch -q origin main
if [ "$(git rev-parse HEAD)" != "$(git rev-parse origin/main)" ]; then
  echo "local main is not pushed" >&2
  exit 1
fi
if git rev-parse -q --verify "refs/tags/v$version" >/dev/null; then
  echo "tag v$version already exists" >&2
  exit 1
fi
if ! grep -q "\"softwareVersion\": \"$version\"" site/index.html; then
  echo "site/index.html softwareVersion is not $version; merge the version bump first" >&2
  exit 1
fi
if ! grep -q "Current state: v$version" AGENTS.md; then
  echo "AGENTS.md current state is not v$version; merge the version bump first" >&2
  exit 1
fi

git tag -a "v$version" -m "Soncore v$version"
git push origin "v$version"
echo "tagged v$version — the Release workflow will publish linux/amd64 and arm64"
