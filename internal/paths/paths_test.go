package paths

import (
	"path/filepath"
	"testing"
)

func TestLegacyLayout(t *testing.T) {
	SetDataDir("")
	workspace := filepath.FromSlash("/home/user/project")

	if got := StateRoot(workspace); got != filepath.Join(workspace, ".minicode") {
		t.Fatalf("StateRoot = %q", got)
	}
	if got := WorkspaceDB(workspace); got != filepath.Join(workspace, ".minicode", "minicode.db") {
		t.Fatalf("WorkspaceDB = %q", got)
	}
	if got := NotesDir(workspace); got != filepath.Join(workspace, ".minicode", "notes") {
		t.Fatalf("NotesDir = %q", got)
	}
	if got := NotesGlobPattern(workspace); got != ".minicode/notes/*.md" {
		t.Fatalf("NotesGlobPattern = %q", got)
	}
	if got := SocketPath(workspace); got != filepath.Join(workspace, ".minicode", "minicode.sock") {
		t.Fatalf("SocketPath = %q", got)
	}
}

func TestCustomDataDir(t *testing.T) {
	root := t.TempDir()
	SetDataDir(root)
	defer SetDataDir("")

	workspace := filepath.FromSlash("/home/user/project")

	if got := StateRoot(workspace); got != root {
		t.Fatalf("StateRoot = %q, want %q", got, root)
	}
	if got := GlobalConfigDB(); got != filepath.Join(root, "config.db") {
		t.Fatalf("GlobalConfigDB = %q", got)
	}
	if got := WorkspaceDB(workspace); got != filepath.Join(root, "minicode.db") {
		t.Fatalf("WorkspaceDB = %q", got)
	}
	if got := MemoryDB(); got != filepath.Join(root, "memory.db") {
		t.Fatalf("MemoryDB = %q", got)
	}
	if got := EmbedModelDir(); got != filepath.Join(root, "embed-model") {
		t.Fatalf("EmbedModelDir = %q", got)
	}
	if got := SocketPath(workspace); got != filepath.Join(root, "minicode.sock") {
		t.Fatalf("SocketPath = %q", got)
	}

	notesGlob := NotesGlobPattern(workspace)
	wantGlob := filepath.ToSlash(filepath.Join(root, "notes", "*.md"))
	if notesGlob != wantGlob {
		t.Fatalf("NotesGlobPattern = %q, want %q", notesGlob, wantGlob)
	}
}
