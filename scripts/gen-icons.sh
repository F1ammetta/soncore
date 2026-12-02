#!/usr/bin/env bash
# Regenerates the favicon/PWA icons from assets/logo.svg.
#
# Drop your logo in assets/logo.svg and run `make logo` (or `make web`).
# rsvg-convert (Arch: extra/librsvg) rasterises SVG without pulling in a
# browser. If it is missing the existing icons are kept, so the build still
# works on machines without it.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
src="$root/assets/logo.svg"
out="$root/web/public/icons"

if [ ! -f "$src" ]; then
  echo "logo: $src not found; keeping existing icons" >&2
  exit 0
fi

mkdir -p "$out"
cp "$src" "$root/web/public/logo.svg"

if command -v rsvg-convert >/dev/null 2>&1; then
  for size in 32 48 180 192 512; do
    rsvg-convert --width "$size" --height "$size" "$src" -o "$out/icon-$size.png"
  done
  echo "logo: regenerated $(ls "$out" | wc -l) icons from assets/logo.svg"
else
  echo "logo: rsvg-convert not found; keeping existing icons (install librsvg)" >&2
fi
