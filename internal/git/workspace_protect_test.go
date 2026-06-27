package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/paths"
)

func TestProtectMinicodeState_NoGit_CreatesGitignore(t *testing.T) {
	if _, err := exec.LookPath("git"); err == nil {
		t.Skip("git is installed; use TestProtectMinicodeState scenarios with git")
	}
	dir := t.TempDir()
	if err := os.MkdirAll(paths.StateRoot(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ProtectMinicodeState(dir); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), ".minicode/") {
		t.Fatalf("expected .minicode/ in .gitignore, got %q", string(data))
	}
}

func TestProtectMinicodeState_ExistingMinicodeNoGit(t *testing.T) {
	dir := t.TempDir()
	state := paths.StateRoot(dir)
	if err := os.MkdirAll(filepath.Join(state, "notes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "minicode.db"), []byte("db"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ProtectMinicodeState(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(state, "minicode.db")); err != nil {
		t.Fatalf("state file should remain: %v", err)
	}
}

func TestProtectMinicodeState_GitIgnoreAlreadyPresent(t *testing.T) {
	dir := t.TempDir()
	ignore := ".minicode/\n"
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(ignore), 0o644); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if err := ProtectMinicodeState(dir); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if string(after) != string(before) {
		t.Fatalf("gitignore changed unexpectedly:\nbefore %q\nafter %q", before, after)
	}
}

func TestProtectMinicodeState_UntracksMinicode(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := initTestRepo(t)
	state := paths.StateRoot(dir)
	if err := os.MkdirAll(state, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "minicode.db"), []byte("db"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := runGitTest(dir, "add", "-f", ".minicode/minicode.db"); err != nil {
		t.Fatal(err)
	}
	if err := runGitTest(dir, "commit", "-m", "track minicode"); err != nil {
		t.Fatal(err)
	}

	if err := ProtectMinicodeState(dir); err != nil {
		t.Fatal(err)
	}
	tracked, err := runGitOutput(dir, "ls-files", "--cached", ".minicode")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(tracked) != "" {
		t.Fatalf(".minicode still tracked: %q", tracked)
	}
	if _, err := os.Stat(filepath.Join(state, "minicode.db")); err != nil {
		t.Fatalf("state file removed from disk: %v", err)
	}
	ignore, err := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if err != nil || !strings.Contains(string(ignore), ".minicode/") {
		t.Fatalf("gitignore missing .minicode/: %v", err)
	}
}
