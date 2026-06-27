package git

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/paths"
)

func TestCreateTaskWorktree_OrphanDirRemoved(t *testing.T) {
	repo := initTestRepo(t)
	taskID := "tsk_01KW3DP3AY75WP7XRCAMA216XG"
	slug := "html"
	branchName := "task/" + taskID + "-" + slug
	worktreeDir := filepath.Join(paths.WorktreesDir(repo), branchName)

	if err := os.MkdirAll(worktreeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worktreeDir, "stale.txt"), []byte("leftover"), 0o644); err != nil {
		t.Fatal(err)
	}

	wt, err := CreateTaskWorktree(repo, taskID, slug, "")
	if err != nil {
		t.Fatalf("CreateTaskWorktree: %v", err)
	}
	if wt.Path != worktreeDir {
		t.Fatalf("path = %q want %q", wt.Path, worktreeDir)
	}
	if _, err := os.Stat(filepath.Join(worktreeDir, "stale.txt")); err == nil {
		t.Fatal("stale file should be gone after worktree recreation")
	}
	if branch, ok := registeredWorktreeBranch(repo, worktreeDir); !ok || branch != branchName {
		t.Fatalf("registered branch = %q ok=%v", branch, ok)
	}
}

func TestCreateTaskWorktree_ReusesExisting(t *testing.T) {
	repo := initTestRepo(t)
	taskID := "tsk_reuse"
	slug := "feat"

	wt1, err := CreateTaskWorktree(repo, taskID, slug, "")
	if err != nil {
		t.Fatal(err)
	}
	wt2, err := CreateTaskWorktree(repo, taskID, slug, "")
	if err != nil {
		t.Fatal(err)
	}
	if wt1.Path != wt2.Path || wt1.BranchName != wt2.BranchName {
		t.Fatalf("reuse mismatch: %+v vs %+v", wt1, wt2)
	}
}

func TestDeleteBranch_BrokenRef(t *testing.T) {
	repo := initTestRepo(t)
	branchName := "task/tsk_broken-html"
	if err := runGitTest(repo, "branch", branchName); err != nil {
		t.Fatal(err)
	}
	refPath := filepath.Join(repo, ".git", "refs", "heads", "task", "tsk_broken-html")
	if err := os.WriteFile(refPath, []byte("deadbeefdeadbeefdeadbeefdeadbeefdeadbeef\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := DeleteBranch(repo, branchName); err != nil {
		t.Fatalf("DeleteBranch broken ref: %v", err)
	}
	if branchRefExists(repo, "refs/heads/"+branchName) {
		t.Fatal("broken branch ref should be gone")
	}

	wt, err := CreateTaskWorktree(repo, "tsk_broken", "html", "")
	if err != nil {
		t.Fatalf("CreateTaskWorktree after broken ref cleanup: %v", err)
	}
	if wt.BranchName != branchName {
		t.Fatalf("branch = %q want %q", wt.BranchName, branchName)
	}
}

func runGitTest(repo string, args ...string) error {
	cmd := exec.Command("git", args...)
	cmd.Dir = repo
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("git %s: %s: %w", strings.Join(args, " "), out, err)
	}
	return nil
}

func initTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %s: %s: %v", strings.Join(args, " "), out, err)
		}
	}
	run("init")
	run("-c", "user.name=test", "-c", "user.email=test@test", "commit", "--allow-empty", "-m", "init")
	return dir
}
