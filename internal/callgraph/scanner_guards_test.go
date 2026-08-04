package callgraph

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIsSourceFile_SkipsGeneratedAndBundledOutput(t *testing.T) {
	cases := []struct {
		name string
		want bool
	}{
		{"app.js", true},
		{"app.min.js", false},
		{"app.min.mjs", false},
		{"vendor.bundle.js", false},
		{"app.js.map", false},
		{"App.MIN.JS", false}, // suffix matching is case-insensitive
		{"main.go", true},
		// Test files are indexed deliberately: excluding them made any helper used
		// only by tests look unreferenced, which is the one false positive a
		// dead-code report must not make. They are flagged as test symbols later.
		{"main_test.go", true},
		{"yarn.lock", false},
		{".hidden.go", false},
		{"widget.rs", true},
	}
	for _, tc := range cases {
		if got := IsSourceFile(filepath.Join("proj", tc.name)); got != tc.want {
			t.Errorf("IsSourceFile(%q) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestIsTestPath(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{"pkg/store_test.go", true},
		{"pkg/store.go", false},
		{"app/component.test.ts", true},
		{"app/component.spec.tsx", true},
		{"app/component.ts", false},
		{"pkg/test_helpers.py", true},
		{"pkg/helpers_test.py", true},
		{"pkg/helpers.py", false},
		{"src/__tests__/thing.js", true},
		{"src/testdata/fixture.go", true},
		{"src/thing.js", false},
	}
	for _, tc := range cases {
		if got := IsTestPath(tc.path); got != tc.want {
			t.Errorf("IsTestPath(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestExtractFile_SkipsOversizedFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "huge.go")

	var buf bytes.Buffer
	buf.WriteString("package huge\n")
	for buf.Len() <= MaxSourceFileBytes {
		buf.WriteString("func Pad" + strings.Repeat("x", 64) + "() {}\n")
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	fs, err := ExtractFile(path, dir)
	if err != nil {
		t.Fatalf("oversized file should skip without error, got %v", err)
	}
	if fs != nil {
		t.Fatalf("expected oversized file to be skipped, got %d defs", len(fs.Defs))
	}
}

func TestExtractFile_SkipsBinaryFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "blob.go")
	// Valid Go source prefix followed by NUL bytes, so only the binary sniff can
	// reject it.
	content := append([]byte("package blob\nfunc F() {}\n"), make([]byte, 32)...)
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}

	fs, err := ExtractFile(path, dir)
	if err != nil {
		t.Fatalf("binary file should skip without error, got %v", err)
	}
	if fs != nil {
		t.Fatalf("expected binary file to be skipped, got %d defs", len(fs.Defs))
	}
}

func TestExtractFile_MissingFileStillReportsNotExist(t *testing.T) {
	dir := t.TempDir()
	_, err := ExtractFile(filepath.Join(dir, "gone.go"), dir)
	if !os.IsNotExist(err) {
		t.Fatalf("expected IsNotExist for missing file, got %v", err)
	}
}

func TestExtractFile_NormalFileStillExtracts(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ok.go")
	if err := os.WriteFile(path, []byte("package ok\n\nfunc Alpha() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fs, err := ExtractFile(path, dir)
	if err != nil {
		t.Fatal(err)
	}
	if fs == nil || len(fs.Defs) == 0 {
		t.Fatal("expected Alpha to be extracted")
	}
}
