#!/usr/bin/env bash
# Build MiniCode for all supported platforms.
# Requires: Node.js 18+, Go 1.26+, npm
#
# Note: linux/arm and linux/386 are excluded — hugot/purego do not support 32-bit.
# CGO_ENABLED=0 keeps cross-compilation simple (no C toolchain).
# Unix PTY uses creack/pty; Windows uses go-pty (ConPTY, also CGO-free).
#
# GRAMMAR_TAGS selects which tree-sitter grammars are embedded. gotreesitter
# embeds all ~206 by default, about 20 MB of the binary; the default below is a
# grammar_subset build with the 41 languages minicode indexes (129.7 MB total
# binary vs 135.5 MB for grammar_set_core, 142 MB for everything). Files whose
# language is not selected are skipped by DetectLanguage during indexing, so
# only symbol-index coverage shrinks — file read/grep/edit are unaffected.
# Build with GRAMMAR_TAGS=grammar_set_core (or empty for all) to widen coverage.
#
# When editing the list: one grammar_subset_<lang> tag per language, names match
# the blob files (e.g. grammar_subset_c_sharp). grammar_subset and
# grammar_set_core are mutually exclusive build tags.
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

# 版本号硬编码进 main.go 源码常量（不再用 -X main.version 注入）：
# manifest 更新后同步 sed 源码，注入失败兜底显示 dev 的问题随之消失。
# manifest 缺失（VERSION=dev）时不改写源码，保留上次的真实版本。
if [ "$VERSION" != "dev" ]; then
  sed -i "s/^var version = \".*\"/var version = \"${VERSION}\"/" "${ROOT}/main.go"
  echo "==> Synced main.go version -> ${VERSION}"
fi

GRAMMAR_TAGS="${GRAMMAR_TAGS-grammar_subset grammar_subset_go grammar_subset_python grammar_subset_javascript grammar_subset_typescript grammar_subset_tsx grammar_subset_java grammar_subset_rust grammar_subset_c grammar_subset_cpp grammar_subset_c_sharp grammar_subset_swift grammar_subset_kotlin grammar_subset_scala grammar_subset_dart grammar_subset_zig grammar_subset_objc grammar_subset_elixir grammar_subset_haskell grammar_subset_bash grammar_subset_php grammar_subset_ruby grammar_subset_perl grammar_subset_lua grammar_subset_r grammar_subset_vue grammar_subset_svelte grammar_subset_angular grammar_subset_html grammar_subset_css grammar_subset_scss grammar_subset_json grammar_subset_yaml grammar_subset_toml grammar_subset_xml grammar_subset_markdown grammar_subset_sql grammar_subset_graphql grammar_subset_proto grammar_subset_make grammar_subset_cmake grammar_subset_dockerfile}"

# ── Embedding runtime dependencies (Linux / fnpack only) ─────────────────────
# The Linux build compiles with CGO + `-tags ORT` so the embedder runs on the
# ONNX Runtime CPU backend (~80x faster than the pure-Go backend). hugot links
# a static Rust tokenizer (libtokenizers.a) at build time; the int8 model and
# libonnxruntime.so are staged into internal/bundle/assets/ and embedded in
# the binary, so the fnpack package ships only the executable (root build.sh).
DEPS_DIR="${ROOT}/.embed-deps"
INT8_MODEL_SHA256="b9837c19ce154ff0726d398ee77abbc03a7faf0476c6f93016c84e531be7ebb5"
BUNDLE_ASSETS_DIR="${ROOT}/internal/bundle/assets"

prepare_deps() {
  mkdir -p "$DEPS_DIR"

  if [ ! -f "$DEPS_DIR/libtokenizers.a" ]; then
    echo "==> Downloading libtokenizers.a (static, linked into the Linux binary)"
    local tok_url="https://github.com/daulet/tokenizers/releases/download/v1.27.0/libtokenizers.linux-amd64.tar.gz"
    curl -fL --retry 3 --max-time 300 -o "$DEPS_DIR/libtokenizers.tar.gz" "$tok_url" \
      || curl -fL --retry 3 --max-time 300 -o "$DEPS_DIR/libtokenizers.tar.gz" \
           "https://ghfast.top/${tok_url}" \
      || { echo "ERROR: cannot download libtokenizers.a" >&2; exit 1; }
    tar -xzf "$DEPS_DIR/libtokenizers.tar.gz" -C "$DEPS_DIR" libtokenizers.a \
      || tar -xzf "$DEPS_DIR/libtokenizers.tar.gz" -C "$DEPS_DIR"
    rm -f "$DEPS_DIR/libtokenizers.tar.gz"
    [ -f "$DEPS_DIR/libtokenizers.a" ] || { echo "ERROR: libtokenizers.a missing after extract" >&2; exit 1; }
  fi

  if [ ! -f "$DEPS_DIR/libonnxruntime.so" ]; then
    echo "==> Downloading libonnxruntime.so (ONNX Runtime CPU)"
    local tmp
    tmp="$(mktemp -d)"
    python3 -m pip download onnxruntime --no-deps -d "$tmp" >/dev/null \
      || { echo "ERROR: pip download onnxruntime failed (need python3+pip)" >&2; rm -rf "$tmp"; exit 1; }
    unzip -o -q "$tmp"/*.whl 'onnxruntime/capi/*' -d "$tmp/x" \
      || { echo "ERROR: cannot extract onnxruntime wheel (need unzip)" >&2; rm -rf "$tmp"; exit 1; }
    local so
    so="$(find "$tmp/x" -name 'libonnxruntime.so.*' | head -1)"
    [ -n "$so" ] || so="$(find "$tmp/x" -name 'libonnxruntime.so' | head -1)"
    [ -n "$so" ] || { echo "ERROR: libonnxruntime.so not found in wheel" >&2; rm -rf "$tmp"; exit 1; }
    cp "$so" "$DEPS_DIR/libonnxruntime.so"
    rm -rf "$tmp"
  fi

  if [ ! -f "$DEPS_DIR/model.onnx" ] || [ "$(sha256sum "$DEPS_DIR/model.onnx" | cut -d' ' -f1)" != "$INT8_MODEL_SHA256" ]; then
    echo "==> Downloading int8 embedding model (~24 MB)"
    curl -fL --retry 3 --max-time 600 -o "$DEPS_DIR/model.onnx" \
      "https://hf-mirror.com/Xenova/bge-small-zh-v1.5/resolve/main/onnx/model_int8.onnx" \
      || { echo "ERROR: cannot download int8 model" >&2; exit 1; }
    echo "$INT8_MODEL_SHA256  $DEPS_DIR/model.onnx" | sha256sum -c - \
      || { echo "ERROR: int8 model checksum mismatch" >&2; exit 1; }
  fi
}

if [ "${1:-}" = "--deps" ]; then
  prepare_deps
  echo "==> Embedding deps ready in ${DEPS_DIR}"
  exit 0
fi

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
  local cgo="${CGO_ENABLED:-0}" tags="$GRAMMAR_TAGS" cgo_ldflags=""
  if [ "$goos" = "linux" ]; then
    # Linux ships the int8 embedding model on the ONNX Runtime backend.
    prepare_deps
    cgo=1
    tags="$GRAMMAR_TAGS ORT"
    cgo_ldflags="-L${DEPS_DIR}"
    # Stage the runtime files for go:embed (internal/bundle). The windows
    # target never reads this directory (build-tagged out), so the parallel
    # build is safe.
    mkdir -p "$BUNDLE_ASSETS_DIR"
    cp -f "$DEPS_DIR/model.onnx" "$BUNDLE_ASSETS_DIR/model.onnx"
    cp -f "$DEPS_DIR/libonnxruntime.so" "$BUNDLE_ASSETS_DIR/libonnxruntime.so"
  fi
  # -gcflags="all=-l" 禁用内联：减少编译期内存峰值与运行时小对象分配
  # （内存优化批量方案项 2；代价是热路径略慢，可接受）。
  # 版本号已由上方 sed 硬编码进 main.go，不再传 -X main.version。
  GOOS="$goos" GOARCH="$goarch" CGO_ENABLED="$cgo" CGO_LDFLAGS="$cgo_ldflags" \
    go build -tags "$tags" -ldflags "-s -w" -gcflags="all=-l" -o "dist/${out}" .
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
