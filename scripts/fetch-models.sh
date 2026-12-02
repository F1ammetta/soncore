#!/usr/bin/env bash
# Downloads the optional CLAP models used for semantic embeddings.
#
# The models are third-party data (Apache-2.0), not part of the AGPL source and
# not bundled: they are ~156 MB and update independently. This pins a specific
# HuggingFace revision and verifies every file, so the server never loads a
# half-downloaded or swapped model.
#
#   make models                  -> ./data/models
#   SONCORE_MODELS_DIR=/var/lib/soncore/models make models
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
dest="${SONCORE_MODELS_DIR:-$root/data/models}"
repo="Xenova/clap-htsat-unfused"
rev="c28f2883575e590e04d3146ff0713c2448d691ba"   # pinned, 2024-10-08
base="https://huggingface.co/${repo}/resolve/${rev}"

mkdir -p "$dest"

fetch() {
  local name="$1" path="$2" sum="$3"
  local target="$dest/$name"
  if [ -f "$target" ] && printf '%s  %s\n' "$sum" "$target" | sha256sum -c --status 2>/dev/null; then
    echo "ok       $name"
    return
  fi
  echo "fetching $name"
  curl -fL --retry 3 --retry-delay 2 -o "$target.part" "$base/$path"
  printf '%s  %s\n' "$sum" "$target.part" | sha256sum -c --status || {
    rm -f "$target.part"
    echo "checksum mismatch for $name" >&2
    exit 1
  }
  mv "$target.part" "$target"
}

fetch clap-audio.onnx      onnx/audio_model_quantized.onnx 3fcff2c8824e7bcb83a983f2a49edab3b60cbcf4872ac70efee517355173bd1f
fetch clap-text.onnx       onnx/text_model_quantized.onnx  1a3df8b197e249816e08415fd040434c44762b2eea7eb7bf8a48a0f0bf3c14e5
fetch clap-tokenizer.json  tokenizer.json                  dc239041d98de27ffc3975473a1a23e3db4c937b23c138c38bbc66588bd247e5

echo
echo "models are in $dest. Add to the server environment:"
echo "  SONCORE_EMBED_MODEL=$dest/clap-audio.onnx"
echo "  SONCORE_EMBED_TEXT_MODEL=$dest/clap-text.onnx"
echo "  SONCORE_EMBED_TOKENIZER=$dest/clap-tokenizer.json"
echo
echo "A binary built with 'make build-embed' is required. Without these files"
echo "the server falls back to the 22-d acoustic vectors."
