package files

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteContentWritesTextFile(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "notes.md")
	if err := os.WriteFile(target, []byte("old"), 0o644); err != nil {
		t.Fatalf("seed file: %v", err)
	}

	stat, err := WriteContent(root, "notes.md", "new\ncontent")
	if err != nil {
		t.Fatalf("WriteContent returned error: %v", err)
	}

	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	if string(data) != "new\ncontent" {
		t.Fatalf("content = %q, want %q", string(data), "new\ncontent")
	}
	if stat.Path != "notes.md" || stat.Size != int64(len("new\ncontent")) || stat.ModTime == 0 {
		t.Fatalf("unexpected stat: %+v", stat)
	}
}

func TestWriteContentRejectsDirectory(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	_, err := WriteContent(root, "docs", "content")
	if err == nil || !strings.Contains(err.Error(), "is a directory") {
		t.Fatalf("error = %v, want directory error", err)
	}
}

func TestWriteContentRejectsPathTraversal(t *testing.T) {
	root := t.TempDir()

	_, err := WriteContent(root, "../outside.txt", "content")
	if err == nil || !strings.Contains(err.Error(), "path traversal not allowed") {
		t.Fatalf("error = %v, want path traversal error", err)
	}
}
