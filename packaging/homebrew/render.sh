#!/usr/bin/env bash
# Writes the tap's formula to stdout from the template beside this script.
# Usage: render.sh <tag> <directory holding the four release archives>
set -euo pipefail

tag=$1
dist=$2
template="$(dirname "$0")/diffora.rb"
args=(-e "s|__VERSION__|${tag#v}|g")
for platform in darwin-arm64 darwin-amd64 linux-arm64 linux-amd64; do
  archive="$dist/diffora-$platform.tar.gz"
  [ -f "$archive" ] || { echo "render.sh: missing $archive" >&2; exit 1; }
  if command -v sha256sum >/dev/null; then
    sha=$(sha256sum "$archive" | cut -d' ' -f1)
  else
    sha=$(shasum -a 256 "$archive" | cut -d' ' -f1)
  fi
  key=$(tr 'a-z-' 'A-Z_' <<<"$platform")
  args+=(-e "s|__SHA256_${key}__|$sha|g")
done
sed "${args[@]}" "$template"
