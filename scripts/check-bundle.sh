#!/usr/bin/env bash
# Fails if the initial JS+CSS payload exceeds the bundle budget. The embedded
# UI ships inside the binary, so growth is a product decision, not a detail.
set -euo pipefail

dir="${1:-internal/webui/dist}"
budget_kb="${BUNDLE_BUDGET_KB:-150}"

if [ ! -d "$dir" ]; then
  echo "bundle: $dir not found (run make web first)" >&2
  exit 1
fi

total=0
while IFS= read -r f; do
  total=$((total + $(gzip -9 -c "$f" | wc -c)))
done < <(find "$dir" -type f \( -name '*.js' -o -name '*.css' \))

kb=$((total / 1024))
printf 'bundle: %d KB gzipped (budget %d KB)\n' "$kb" "$budget_kb"
if [ "$kb" -gt "$budget_kb" ]; then
  echo "bundle: over budget" >&2
  exit 1
fi
