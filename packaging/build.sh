#!/usr/bin/env bash
# Builds the release archive for the machine this runs on:
# dist/diffora-<os>-<arch>.tar.gz
#
# Tree-sitter needs cgo, so each platform is built on its own runner instead of
# being cross-compiled. Linux binaries are linked statically, so they run on any
# distribution (including Alpine) whatever its C library.
set -euo pipefail
cd "$(dirname "$0")/.."

os=$(go env GOOS)
arch=$(go env GOARCH)
ldflags="-s -w"
tags=""
case "$os" in
  linux)
    ldflags="$ldflags -linkmode external -extldflags -static"
    # Go's own DNS and user lookups: glibc's do not work when linked statically.
    tags="netgo,osusergo"
    ;;
  darwin)
    export MACOSX_DEPLOYMENT_TARGET=13.0
    ;;
esac

stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
CGO_ENABLED=1 go build -trimpath -tags "$tags" -ldflags "$ldflags" -o "$stage/diffora" ./cmd/diffora
cp LICENSE NOTICE "$stage/"
mkdir -p dist
tar -czf "dist/diffora-$os-$arch.tar.gz" -C "$stage" diffora LICENSE NOTICE
echo "dist/diffora-$os-$arch.tar.gz"
