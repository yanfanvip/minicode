package files

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveWorkspacePath(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "internal", "server")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	abs, rel, err := ResolveWorkspacePath(root, "internal/server")
	if err != nil {
		t.Fatal(err)
	}
	if rel != "internal/server" {
		t.Fatalf("rel = %q", rel)
	}
	if !strings.HasSuffix(filepath.ToSlash(abs), "internal/server") {
		t.Fatalf("abs = %q", abs)
	}

	_, _, err = ResolveWorkspacePath(root, "../etc/passwd")
	if err == nil {
		t.Fatal("expected traversal error")
	}

	_, _, err = ResolveWorkspacePath(root, "internal/../../outside")
	if err == nil {
		t.Fatal("expected escape error")
	}

	abs, rel, err = ResolveWorkspacePath(root, "")
	if err != nil {
		t.Fatal(err)
	}
	if rel != "" || abs != filepath.Clean(root) {
		t.Fatalf("root: abs=%q rel=%q", abs, rel)
	}
}

func TestListEntries(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "node_modules", "pkg"), 0o755)
	os.Mkdir(filepath.Join(root, "src"), 0o755)
	os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n"), 0o644)

	entries, err := ListEntries(root, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 {
		t.Fatalf("expected 3 entries, got %d", len(entries))
	}

	var nmEntry *Entry
	for i := range entries {
		if entries[i].Name == "node_modules" {
			nmEntry = &entries[i]
			break
		}
	}
	if nmEntry == nil || nmEntry.Expandable {
		t.Fatalf("node_modules should not be expandable: %+v", nmEntry)
	}
}

func TestReadContentBinary(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "bin.dat")
	os.WriteFile(path, []byte{0, 1, 2, 3}, 0o644)

	content, err := ReadContent(root, "bin.dat", 0, 200, false)
	if err != nil {
		t.Fatal(err)
	}
	if !content.Binary {
		t.Fatal("expected binary")
	}
}

func TestReadContentFullFile(t *testing.T) {
	root := t.TempDir()
	var lines []string
	for i := 0; i < 250; i++ {
		lines = append(lines, "line")
	}
	os.WriteFile(filepath.Join(root, "big.txt"), []byte(strings.Join(lines, "\n")), 0o644)

	content, err := ReadContent(root, "big.txt", 0, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if content.Truncated {
		t.Fatal("expected full file")
	}
	if content.TotalLines != 250 {
		t.Fatalf("totalLines = %d", content.TotalLines)
	}
	if len(strings.Split(content.Content, "\n")) != 250 {
		t.Fatal("expected all lines in content")
	}
}

func TestReadContentPagination(t *testing.T) {
	root := t.TempDir()
	var lines []string
	for i := 0; i < 250; i++ {
		lines = append(lines, "line")
	}
	os.WriteFile(filepath.Join(root, "big.txt"), []byte(strings.Join(lines, "\n")), 0o644)

	content, err := ReadContent(root, "big.txt", 0, 200, false)
	if err != nil {
		t.Fatal(err)
	}
	if !content.Truncated {
		t.Fatal("expected truncated")
	}
}

func TestReadContentTooLarge(t *testing.T) {
	root := t.TempDir()
	data := make([]byte, MaxReadBytes+1)
	os.WriteFile(filepath.Join(root, "huge.txt"), data, 0o644)

	content, err := ReadContent(root, "huge.txt", 0, 200, false)
	if err != nil {
		t.Fatal(err)
	}
	if !content.TooLarge {
		t.Fatal("expected tooLarge")
	}
}

func TestReadContentNeedsConfirm(t *testing.T) {
	root := t.TempDir()
	data := make([]byte, ConfirmPreviewBytes+1)
	for i := range data {
		data[i] = 'a'
	}
	os.WriteFile(filepath.Join(root, "large.txt"), data, 0o644)

	content, err := ReadContent(root, "large.txt", 0, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if !content.NeedsConfirm {
		t.Fatal("expected needsConfirm")
	}
	if content.Content != "" {
		t.Fatal("expected no content before confirm")
	}

	content, err = ReadContent(root, "large.txt", 0, 0, true)
	if err != nil {
		t.Fatal(err)
	}
	if content.NeedsConfirm {
		t.Fatal("expected content after confirm")
	}
	if content.Content == "" {
		t.Fatal("expected content after confirm")
	}
}

func TestStatFile(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "a.go"), []byte("package main\n"), 0o644)

	stat, err := StatFile(root, "a.go")
	if err != nil {
		t.Fatal(err)
	}
	if stat.Binary {
		t.Fatal("expected text file")
	}
	if stat.Path != "a.go" {
		t.Fatalf("path = %q", stat.Path)
	}
}

func TestSearchFiles(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "pkg", "a"), 0o755)
	os.WriteFile(filepath.Join(root, "pkg", "a", "routes.go"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(root, "readme.md"), []byte("x"), 0o644)

	results, err := SearchFiles(root, "routes", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Path != "pkg/a/routes.go" {
		t.Fatalf("unexpected results: %+v", results)
	}
}
