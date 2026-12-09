package provider

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/bundle"
)

// TestBundledModelSource_EmbeddedOrFallback pins the source order: the
// embedded copy wins when the build staged one; otherwise the lookup falls
// back to model.onnx next to the executable (absent under `go test`), so it
// reports ok=false and callers reach the download path.
func TestBundledModelSource_EmbeddedOrFallback(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("bundle only stages assets on linux")
	}
	src, name, ok := bundledModelSource()
	if len(bundle.Model()) > 0 {
		if !ok {
			t.Fatal("embedded model exists but bundledModelSource reported no source")
		}
		if name != "embedded" {
			t.Fatalf("expected embedded source, got %q", name)
		}
		if len(src) == 0 {
			t.Fatal("embedded source is empty")
		}
		return
	}
	// No staged assets (plain `go test` build) and no model next to the test
	// binary: the source must be reported missing, not fabricated.
	if ok {
		t.Fatalf("expected no bundled source, got %q (%d bytes)", name, len(src))
	}
}

// TestEmbeddedOrtLibDir_ReleasesNothingWithoutAsset keeps the ONNX Runtime
// materialization a no-op when the build carries no embedded library, and
// verifies the content-addressed release when assets are staged.
func TestEmbeddedOrtLibDir_Materialize(t *testing.T) {
	if len(bundle.OrtLibrary()) == 0 {
		if dir, ok := embeddedOrtLibDir(); ok {
			t.Fatalf("expected no embedded ORT dir, got %q", dir)
		}
		return
	}
	// Assets staged (source/build.sh ran): the library must be released into
	// the embed cache with the exact embedded size.
	t.Setenv("MINICODE_EMBED_MODEL_DIR", t.TempDir())
	dir, ok := embeddedOrtLibDir()
	if !ok {
		t.Fatal("expected embedded ORT dir")
	}
	st, err := os.Stat(filepath.Join(dir, "libonnxruntime.so"))
	if err != nil {
		t.Fatalf("released library missing: %v", err)
	}
	if st.Size() != int64(len(bundle.OrtLibrary())) {
		t.Fatalf("released size %d, want %d", st.Size(), len(bundle.OrtLibrary()))
	}
	if dir2, ok := embeddedOrtLibDir(); !ok || dir2 != dir {
		t.Fatalf("second call not idempotent: %q ok=%v", dir2, ok)
	}
}
