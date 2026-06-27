package tool

import (
	"path/filepath"
	"testing"
)

func TestGuardWritablePath_blocksMinicodeUnderProject(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo")
	worktree := filepath.Join(repo, ".minicode", "worktrees", "task", "demo")
	state := filepath.Join(repo, ".minicode", "minicode.db")
	nested := filepath.Join(worktree, ".minicode", "notes", "x.md")
	src := filepath.Join(worktree, "src", "main.go")

	if err := GuardWritablePath(worktree, repo, state); err == nil {
		t.Fatal("expected block under project .minicode")
	}
	if err := GuardWritablePath(worktree, repo, nested); err == nil {
		t.Fatal("expected block under worktree .minicode")
	}
	if err := GuardWritablePath(worktree, repo, src); err != nil {
		t.Fatalf("expected src writable: %v", err)
	}
	if err := GuardWritablePath(worktree, repo, filepath.Join(repo, ".minicode", "notes", "n.md")); err == nil {
		t.Fatal("expected block on project notes path")
	}
}

func TestWriteTool_blocksMinicodePath(t *testing.T) {
	repo := t.TempDir()
	worktree := filepath.Join(repo, ".minicode", "worktrees", "task", "demo")
	target := filepath.Join(worktree, ".minicode", "notes", "n.md")

	_, err := WriteTool{}.Execute(t.Context(), []byte(`{"path":".minicode/notes/n.md","content":"x"}`), Context{
		SessionDir: worktree,
		ProjectDir: repo,
	})
	if err == nil {
		t.Fatal("expected write to .minicode to fail")
	}
	_ = target
}
