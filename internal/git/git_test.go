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

func TestCleanupPlanIntegrationBranches(t *testing.T) {
	repo := initTestRepo(t)
	target := GetCurrentBranch(repo)
	if target == "" {
		target = "master"
	}
	chain := "chain/demo-plan"
	taskBranch := "task/feature-a"
	for _, b := range []string{chain, taskBranch} {
		if err := runGitTest(repo, "branch", b); err != nil {
			t.Fatalf("create branch %s: %v", b, err)
		}
	}
	CleanupPlanIntegrationBranches(repo, target, chain, []string{taskBranch, target, chain, taskBranch})
	if gitBranchExists(t, repo, chain) {
		t.Fatalf("chain branch should be deleted")
	}
	if gitBranchExists(t, repo, taskBranch) {
		t.Fatalf("task branch should be deleted")
	}
	if !gitBranchExists(t, repo, target) {
		t.Fatalf("target branch must remain")
	}
}

func gitBranchExists(t *testing.T, repo, name string) bool {
	t.Helper()
	return BranchExists(repo, name)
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

func TestCreateTaskWorktree_StripsNestedMinicode(t *testing.T) {
	repo := initTestRepo(t)
	worktreeDir := filepath.Join(paths.WorktreesDir(repo), "task/tsk_nominicode-demo")

	wt, err := CreateTaskWorktree(repo, "tsk_nominicode", "demo", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(wt.Path, ".minicode", "notes"), 0o755); err != nil {
		t.Fatal(err)
	}
	stripNestedMinicodeInWorktree(wt.Path)
	if _, err := os.Stat(filepath.Join(wt.Path, ".minicode")); !os.IsNotExist(err) {
		t.Fatalf(".minicode should be removed from worktree, stat err=%v", err)
	}
	_ = worktreeDir
}

func TestMergeChainIntoHEAD_UpdatesWorkingTree(t *testing.T) {
	repo := initTestRepo(t)
	if err := runGitTest(repo, "branch", "chain/demo"); err != nil {
		t.Fatal(err)
	}
	taskWT, err := CreateTaskWorktree(repo, "tsk_head", "feat", "chain/demo")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(taskWT.Path, "tree.html"), []byte("tree"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CommitAllChanges(taskWT.Path, "feat: add tree.html"); err != nil {
		t.Fatal(err)
	}
	if err := MergeTaskBranch(repo, "chain/demo", taskWT.BranchName, "Add tree"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo, "tree.html")); err == nil {
		t.Fatal("tree.html should not exist on master before integration")
	}
	if err := MergeChainIntoHEAD(repo, "chain/demo", "Tree plan"); err != nil {
		t.Fatalf("MergeChainIntoHEAD: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, "tree.html")); err != nil {
		t.Fatalf("tree.html should appear in project directory: %v", err)
	}
}

func TestMergeChainIntoHEAD_PreservesMinicodeState(t *testing.T) {
	repo := initTestRepo(t)
	stateRoot := filepath.Join(repo, ".minicode")
	if err := os.MkdirAll(stateRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(stateRoot, "minicode.db")
	if err := os.WriteFile(marker, []byte("state"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := runGitTest(repo, "branch", "chain/preserve"); err != nil {
		t.Fatal(err)
	}
	taskWT, err := CreateTaskWorktree(repo, "tsk_preserve", "feat", "chain/preserve")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(taskWT.Path, "out.txt"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CommitAllChanges(taskWT.Path, "feat: add out.txt"); err != nil {
		t.Fatal(err)
	}
	if err := MergeTaskBranch(repo, "chain/preserve", taskWT.BranchName, "Add out"); err != nil {
		t.Fatal(err)
	}
	if err := MergeChainIntoHEAD(repo, "chain/preserve", "Preserve state"); err != nil {
		t.Fatalf("MergeChainIntoHEAD: %v", err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf(".minicode state should survive integration merge: %v", err)
	}
}

func TestStripNestedMinicodeInWorktree_SkipsProjectRoot(t *testing.T) {
	repo := initTestRepo(t)
	stateRoot := filepath.Join(repo, ".minicode")
	if err := os.MkdirAll(filepath.Join(stateRoot, "notes"), 0o755); err != nil {
		t.Fatal(err)
	}
	stripNestedMinicodeInWorktree(repo)
	if _, err := os.Stat(stateRoot); err != nil {
		t.Fatalf("project .minicode must not be removed when dir is repo root: %v", err)
	}
}

func TestCommitAllChanges_DoesNotDeleteMinicodeFromHistory(t *testing.T) {
	repo := initTestRepo(t)
	stateRoot := filepath.Join(repo, ".minicode")
	if err := os.MkdirAll(stateRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stateRoot, "minicode.db"), []byte("db"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Simulate .minicode accidentally tracked on main.
	if err := runGitTest(repo, "add", "-f", ".minicode/minicode.db"); err != nil {
		t.Fatal(err)
	}
	if err := runGitTest(repo, "commit", "-m", "accidental track"); err != nil {
		t.Fatal(err)
	}

	taskWT, err := CreateTaskWorktree(repo, "tsk_nodel", "feat", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(taskWT.Path, "feature.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CommitAllChanges(taskWT.Path, "feat: add feature"); err != nil {
		t.Fatal(err)
	}
	show, err := runGitOutput(taskWT.Path, "show", "--name-status", "--format=", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(show, "D\t.minicode") || strings.Contains(show, "D\t.minicode/") {
		t.Fatalf("task commit must not record .minicode deletion:\n%s", show)
	}
	if _, err := os.Stat(filepath.Join(stateRoot, "minicode.db")); err != nil {
		t.Fatalf(".minicode on disk should survive CommitAllChanges: %v", err)
	}
}

func TestMergeTaskBranch_LeavesLegacyDirtyWorktreeUntouched(t *testing.T) {
	repo := initTestRepo(t)
	chainBranch := "chain/test-plan"

	if err := runGitTest(repo, "branch", chainBranch); err != nil {
		t.Fatal(err)
	}

	taskWT, err := CreateTaskWorktree(repo, "tsk_dirty", "html", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(taskWT.Path, "feature.txt"), []byte("task work"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CommitAllChanges(taskWT.Path, "feat: task change"); err != nil {
		t.Fatal(err)
	}

	// Legacy fixed-path merge worktree with uncommitted changes — must not be touched.
	legacyDir := filepath.Join(paths.ChainMergesDir(repo), strings.ReplaceAll(chainBranch, "/", "-"))
	if err := os.MkdirAll(filepath.Dir(legacyDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := runGitTest(repo, "worktree", "add", legacyDir, chainBranch); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = runGit(repo, "worktree", "remove", "--force", legacyDir)
	})
	const dirtyContent = "dirty-uncommitted"
	if err := os.WriteFile(filepath.Join(legacyDir, "clock.html"), []byte(dirtyContent), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := MergeTaskBranch(repo, chainBranch, taskWT.BranchName, "Ephemeral merge"); err != nil {
		t.Fatalf("MergeTaskBranch: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(legacyDir, "clock.html"))
	if err != nil {
		t.Fatalf("legacy dirty file missing: %v", err)
	}
	if string(got) != dirtyContent {
		t.Fatalf("legacy dirty file changed: got %q", string(got))
	}

	out, err := runGitOutput(repo, "log", chainBranch, "--oneline", "-3")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "merge:") {
		t.Fatalf("expected merge commit on chain branch, log:\n%s", out)
	}
}

func TestMergeTaskBranch_CreatesChainBranchIfMissing(t *testing.T) {
	repo := initTestRepo(t)
	chainBranch := "chain/missing-at-merge"

	taskWT, err := CreateTaskWorktree(repo, "tsk_merge", "feat", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(taskWT.Path, "feature.txt"), []byte("task work"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CommitAllChanges(taskWT.Path, "feat: task change"); err != nil {
		t.Fatal(err)
	}

	if BranchExists(repo, chainBranch) {
		t.Fatal("chain branch should not exist before merge")
	}
	if err := MergeTaskBranch(repo, chainBranch, taskWT.BranchName, "Late chain create"); err != nil {
		t.Fatalf("MergeTaskBranch: %v", err)
	}
	if !BranchExists(repo, chainBranch) {
		t.Fatal("chain branch should exist after merge")
	}
	out, err := runGitOutput(repo, "log", chainBranch, "--oneline", "-3")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "merge:") {
		t.Fatalf("expected merge commit on chain branch, log:\n%s", out)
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
