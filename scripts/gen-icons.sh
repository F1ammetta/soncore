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

mkdir -p "$out" "$root/site/assets/icons"
cp "$src" "$root/web/public/logo.svg"
cp "$src" "$root/site/assets/logo.svg"
if [ -f "$root/assets/logo.png" ]; then
  cp "$root/assets/logo.png" "$root/web/public/logo.png"
  cp "$root/assets/logo.png" "$root/site/assets/logo.png"
fi

if command -v rsvg-convert >/dev/null 2>&1; then
  for size in 32 48 180 192 512; do
    rsvg-convert --width "$size" --height "$size" "$src" -o "$out/icon-$size.png"
    cp "$out/icon-$size.png" "$root/site/assets/icons/icon-$size.png"
  done
  if [ -f "$root/site/assets/og.svg" ]; then
    rsvg-convert --width 1200 --height 630 "$root/site/assets/og.svg" -o "$root/site/assets/og.png"
  fi
  echo "logo: regenerated $(ls "$out" | wc -l) icons for web and site"
else
  echo "logo: rsvg-convert not found; keeping existing icons (install librsvg)" >&2
fi
