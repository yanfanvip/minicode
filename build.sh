#!/usr/bin/env bash
# Build MiniCode for all supported platforms.
# Requires: Node.js 18+, Go 1.26+, npm
#
# Note: linux/arm and linux/386 are excluded — hugot/purego do not support 32-bit.
# CGO_ENABLED=0 keeps cross-compilation simple (no C toolchain).
# Unix PTY uses creack/pty; Windows uses go-pty (ConPTY, also CGO-free).
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$ROOT"

echo "==> Building web UI..."
(cd web && npm install && npm run build)

echo "==> Building Go binaries (CGO_ENABLED=0)..."
mkdir -p dist

# Ensure go-winres is available for embedding Windows manifest & version info.
# This helps reduce antivirus false positives on Windows builds.
if ! command -v go-winres &>/dev/null; then
  echo "==> Installing go-winres..."
  go install github.com/tc-hib/go-winres@latest
fi

build_one() {
  local goos=$1 goarch=$2 out=$3
  echo "==> ${goos}/${goarch} -> dist/${out}"
  GOOS="$goos" GOARCH="$goarch" CGO_ENABLED=0 \
    go build -ldflags "-s -w" -o "dist/${out}" .
}

build_one linux   amd64 minicode-linux-amd64

# Windows build: embed manifest and version info via go-winres.
# The .syso files are auto-picked up by `go build` when GOOS=windows.
echo "==> Generating Windows resources (manifest + version info)..."
(cd winres && go-winres make --arch amd64)
build_one windows amd64 minicode-windows-amd64.exe
# Clean up generated .syso files so they don't leak into git
rm -f winres/rsrc_windows_*.syso

echo "==> Done. Artifacts in dist/"
ls -lh dist/
