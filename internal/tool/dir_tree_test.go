package tool

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFormatFilesystemTree_DefaultDepth(t *testing.T) {
	root := t.TempDir()
	mustMkdirAll(t, filepath.Join(root, "src", "pkg"))
	mustWriteFile(t, filepath.Join(root, "README.md"), "hi")
	mustWriteFile(t, filepath.Join(root, "src", "main.go"), "package main")
	mustWriteFile(t, filepath.Join(root, "src", "pkg", "util.go"), "package pkg")

	got, err := formatFilesystemTree(root, defaultFilesystemTreeMaxDepth)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "|-- src/") {
		t.Fatalf("missing depth-1 dir:\n%s", got)
	}
	if !strings.Contains(got, "|--|-- main.go") {
		t.Fatalf("missing depth-2 file:\n%s", got)
	}
	if !strings.Contains(got, "|--|-- pkg/") {
		t.Fatalf("missing depth-2 dir:\n%s", got)
	}
	if strings.Contains(got, "util.go") {
		t.Fatalf("depth-4 file should be truncated:\n%s", got)
	}
	if !strings.Contains(got, "truncated at depth 3") {
		t.Fatalf("expected truncation footer:\n%s", got)
	}
}

func TestFormatFilesystemTree_SkipsNodeModules(t *testing.T) {
	root := t.TempDir()
	mustMkdirAll(t, filepath.Join(root, "node_modules", "pkg"))
	mustWriteFile(t, filepath.Join(root, "node_modules", "pkg", "index.js"), "x")

	got, err := formatFilesystemTree(root, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "|-- node_modules/") {
		t.Fatalf("expected node_modules entry:\n%s", got)
	}
	if strings.Contains(got, "index.js") {
		t.Fatalf("should not recurse into node_modules:\n%s", got)
	}
}

func mustMkdirAll(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func mustWriteFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
