#!/usr/bin/env bash
# Build MiniCode for all supported platforms.
# Requires: Node.js 18+, Go 1.26+, npm
#
# Note: linux/arm and linux/386 are excluded — hugot/purego do not support 32-bit.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$ROOT"

echo "==> Building web UI..."
(cd web && npm install && npm run build)

echo "==> Building Go binaries (CGO_ENABLED=0)..."
mkdir -p dist

build_one() {
  local goos=$1 goarch=$2 out=$3
  echo "==> ${goos}/${goarch} -> dist/${out}"
  GOOS="$goos" GOARCH="$goarch" CGO_ENABLED=0 \
    go build -ldflags "-s -w" -o "dist/${out}" .
}

build_one linux   amd64 minicode-linux-amd64
build_one linux   arm64 minicode-linux-arm64
build_one darwin  amd64 minicode-darwin-amd64
build_one darwin  arm64 minicode-darwin-arm64
build_one windows amd64 minicode-windows-amd64.exe
build_one windows arm64 minicode-windows-arm64.exe

echo "==> Done. Artifacts in dist/"
ls -lh dist/
