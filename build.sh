#!/usr/bin/env bash
# Build MiniCode for all supported platforms.
# Requires: Node.js 18+, Go 1.26+, npm
#
# Note: linux/arm and linux/386 are excluded — hugot/purego do not support 32-bit.
# CGO_ENABLED=0 keeps cross-compilation simple (no C toolchain).
# Set CGO_ENABLED=1 to build with XLA/CUDA support for GPU-accelerated embeddings.
# Unix PTY uses creack/pty; Windows uses go-pty (ConPTY, also CGO-free).
#
# GRAMMAR_TAGS selects which tree-sitter grammars are embedded. gotreesitter
# embeds all ~206 by default, about 20 MB of the binary; grammar_set_core keeps the
# ~55 mainstream languages, which covers every language with a hand-written
# extractor here. Build with GRAMMAR_TAGS= to embed all of them again.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$ROOT"

# Read version from fn-apps/manifest (default to "dev" if not found)
VERSION_FILE="${ROOT}/../fn-apps/manifest"
VERSION="dev"
if [ -f "$VERSION_FILE" ]; then
  VERSION=$(grep -E '^version\s*=' "$VERSION_FILE" | sed 's/.*=\s*//')
fi
echo "==> Building version: ${VERSION}"

GRAMMAR_TAGS="${GRAMMAR_TAGS-grammar_set_core}"

echo "==> Building web UI..."
(
  cd web
  # npm install is skipped when the lockfile has not moved since the last one. Delete
  # web/node_modules/.lock-stamp to force it.
  stamp="node_modules/.lock-stamp"
  lock_hash="$(sha256sum package-lock.json | cut -d' ' -f1)"
  if [ ! -d node_modules ] || [ ! -f "$stamp" ] || [ "$(cat "$stamp")" != "$lock_hash" ]; then
    npm install
    printf '%s' "$lock_hash" > "$stamp"
  else
    echo "==> Dependencies up to date (package-lock.json unchanged)"
  fi
  npm run build
)

# Remove stale release binaries accidentally written into web/dist by older scripts.
rm -f web/dist/minicode-* web/dist/*.exe

echo "==> Building Go binaries (CGO_ENABLED=${CGO_ENABLED:-0}, tags='${GRAMMAR_TAGS}')..."
mkdir -p dist

build_one() {
  local goos=$1 goarch=$2 out=$3
  GOOS="$goos" GOARCH="$goarch" CGO_ENABLED="${CGO_ENABLED:-0}" \
    go build -tags "$GRAMMAR_TAGS" -ldflags "-s -w -X main.version=${VERSION}" -o "dist/${out}" .
}

# The targets share nothing — a separate build cache entry per GOOS, separate output
# files — so they run at once.
declare -a pids=()
declare -a labels=()
for target in "linux amd64 minicode-linux-amd64" "windows amd64 minicode-windows-amd64.exe"; do
  read -r goos goarch out <<<"$target"
  echo "==> ${goos}/${goarch} -> dist/${out}"
  build_one "$goos" "$goarch" "$out" &
  pids+=("$!")
  labels+=("${goos}/${goarch}")
done

failed=0
for i in "${!pids[@]}"; do
  if ! wait "${pids[$i]}"; then
    echo "ERROR: go build failed for ${labels[$i]}" >&2
    failed=1
  fi
done
[ "$failed" -eq 0 ] || exit 1

echo "==> Done. Artifacts in dist/"
ls -lh dist/
