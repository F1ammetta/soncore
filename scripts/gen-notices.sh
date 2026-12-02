#!/usr/bin/env bash
# Collects the licence texts of everything distributed with a Soncore binary.
# Run before attaching artifacts to a release: `make notices`.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
out="${OUT:-$root/dist/THIRD_PARTY_NOTICES.txt}"
mkdir -p "$(dirname "$out")"
: > "$out"

emit() { printf '\n\n===== %s =====\n\n' "$1" >> "$out"; }

append_licenses() {
  local dir="$1" label="$2"
  find "$dir" -maxdepth 1 -type f \
    \( -iname 'LICENSE*' -o -iname 'COPYING*' -o -iname 'NOTICE*' \) 2>/dev/null |
    sort | while read -r f; do
      emit "$label :: $(basename "$f")"
      cat "$f" >> "$out"
    done
}

{
  echo "Soncore — third-party notices"
  echo "Generated $(date -u +%Y-%m-%dT%H:%M:%SZ)"
  echo
  echo "Soncore is AGPL-3.0. This file bundles the notices of the code and"
  echo "runtime that ship inside the binary; see THIRD_PARTY.md for the map."
} >> "$out"

emit "Soncore (AGPL-3.0)"
cat "$root/LICENSE" >> "$out"

if command -v go >/dev/null 2>&1; then
  while IFS='|' read -r path version dir; do
    [ -n "${dir:-}" ] || continue
    append_licenses "$dir" "$path $version (Go)"
  done < <(cd "$root" && go list -m -f '{{if .Dir}}{{.Path}}|{{.Version}}|{{.Dir}}{{end}}' all)
fi

if command -v cargo >/dev/null 2>&1 && command -v python3 >/dev/null 2>&1; then
  while IFS='|' read -r name version dir; do
    [ -n "${dir:-}" ] || continue
    case "$name" in soncore_dsp) continue ;; esac
    append_licenses "$dir" "$name $version (Rust)"
  done < <(cargo metadata --format-version 1 \
    --manifest-path "$root/rust/soncore_dsp/Cargo.toml" 2>/dev/null |
    python3 -c "
import json, os, sys
for p in json.load(sys.stdin)['packages']:
    print(p['name'] + '|' + p['version'] + '|' + os.path.dirname(p['manifest_path']))
")
fi

if [ -f "$root/web/node_modules/svelte/LICENSE.md" ]; then
  emit "Svelte (MIT)"
  cat "$root/web/node_modules/svelte/LICENSE.md" >> "$out"
fi

emit "Component map and ONNX Runtime notice"
cat "$root/THIRD_PARTY.md" >> "$out"

echo "notices: $out ($(wc -c < "$out") bytes)"
