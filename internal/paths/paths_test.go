package paths

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkspaceStateAlwaysUnderProject(t *testing.T) {
	root := t.TempDir()
	SetDataDir(root)
	defer SetDataDir("")

	workspace := filepath.FromSlash("/home/user/project")

	if got := StateRoot(workspace); got != filepath.Join(workspace, ".minicode") {
		t.Fatalf("StateRoot = %q", got)
	}
	if got := WorkspaceDB(workspace); got != filepath.Join(workspace, ".minicode", "minicode.db") {
		t.Fatalf("WorkspaceDB = %q", got)
	}
	if got := MemoryDB(workspace); got != filepath.Join(workspace, ".minicode", "memory.db") {
		t.Fatalf("MemoryDB = %q", got)
	}
	if got := NotesDir(workspace); got != filepath.Join(workspace, ".minicode", "notes") {
		t.Fatalf("NotesDir = %q", got)
	}
	if got := NotesGlobPattern(workspace); got != ".minicode/notes/*.md" {
		t.Fatalf("NotesGlobPattern = %q", got)
	}
	if got := PlansDir(workspace); got != filepath.Join(workspace, ".minicode", "plan") {
		t.Fatalf("PlansDir = %q", got)
	}
	if got := PlansGlobPattern(workspace); got != ".minicode/plan/*.md" {
		t.Fatalf("PlansGlobPattern = %q", got)
	}
}

func TestCustomSocketPath(t *testing.T) {
	root := t.TempDir()
	SetDataDir(root)
	SetSocketPath(filepath.Join(root, "run", "custom.sock"))
	defer func() {
		SetSocketPath("")
		SetDataDir("")
	}()

	if got := SocketPath(""); got != filepath.Join(root, "run", "custom.sock") {
		t.Fatalf("SocketPath = %q", got)
	}
}

func TestGlobalRootSeparateFromWorkspace(t *testing.T) {
	root := t.TempDir()
	SetDataDir(root)
	defer SetDataDir("")

	workspace := filepath.FromSlash("/home/user/project")

	if got := GlobalConfigDB(); got != filepath.Join(root, "config.db") {
		t.Fatalf("GlobalConfigDB = %q", got)
	}
	if got := GlobalMCPConfigPath(); got != filepath.Join(root, "mcp.json") {
		t.Fatalf("GlobalMCPConfigPath = %q", got)
	}
	if got := EmbedModelDir(); got != filepath.Join(root, "embed-model") {
		t.Fatalf("EmbedModelDir = %q", got)
	}
	if got := SocketPath(workspace); got != filepath.Join(root, "minicode.sock") {
		t.Fatalf("SocketPath = %q", got)
	}
	if got := StateRoot(workspace); got == root {
		t.Fatal("StateRoot must not equal global root")
	}
}

func TestLegacyGlobalRootBeforeInit(t *testing.T) {
	SetDataDir("")
	home, _ := filepath.Abs(".")
	_ = home
	if GlobalRoot() == "" {
		t.Fatal("GlobalRoot should not be empty")
	}
}

func TestEnsureGitignore(t *testing.T) {
	workspace := t.TempDir()
	if err := EnsureGitignore(workspace); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(workspace, ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), ".minicode/") {
		t.Fatalf("expected .minicode/ in .gitignore, got %q", string(data))
	}
	if !strings.Contains(string(data), "minicode workspace state") {
		t.Fatalf("expected header comment in new .gitignore")
	}
	if err := EnsureGitignore(workspace); err != nil {
		t.Fatal(err)
	}
}

func TestEnsureGitignore_ExistingEntryUnchanged(t *testing.T) {
	workspace := t.TempDir()
	original := "node_modules/\n.minicode\n"
	if err := os.WriteFile(filepath.Join(workspace, ".gitignore"), []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := EnsureGitignore(workspace); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(workspace, ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != original {
		t.Fatalf("gitignore changed: %q", string(data))
	}
}

func TestEnsureGitignore_AppendsToExistingFile(t *testing.T) {
	workspace := t.TempDir()
	if err := os.WriteFile(filepath.Join(workspace, ".gitignore"), []byte("dist/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := EnsureGitignore(workspace); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(workspace, ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "dist/") || !strings.Contains(string(data), ".minicode/") {
		t.Fatalf("expected merged gitignore, got %q", string(data))
	}
}
