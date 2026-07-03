package git

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/paths"
)

// TaskWorktree holds the result of creating a worktree for a task.
type TaskWorktree struct {
	BranchName string
	Path       string // absolute path to the worktree directory
}

// CreateTaskWorktree creates a git worktree for a task. Each worktree is an
// independent checkout on its own branch, so multiple agents can work in parallel
// without interfering with each other. The worktree lives under <repo>/.minicode/worktrees/<branchName>.
// If baseBranch is non-empty the new branch is created from that branch instead of HEAD,
// enabling stacked PRs for dependent tasks.
func CreateTaskWorktree(repoDir string, taskID string, slug string, baseBranch string) (*TaskWorktree, error) {
	branchName := fmt.Sprintf("task/%s-%s", taskID, slug)
	worktreeDir := filepath.Join(paths.WorktreesDir(repoDir), branchName)

	// Ensure the worktrees parent dir exists
	if err := os.MkdirAll(filepath.Dir(worktreeDir), 0o755); err != nil {
		return nil, fmt.Errorf("create worktree parent dir: %w", err)
	}

	// Ensure the repo has at least one commit, otherwise git branch from HEAD fails
	if err := ensureRepoHasCommits(repoDir); err != nil {
		return nil, fmt.Errorf("ensure repo has commits: %w", err)
	}

	// Create branch from baseBranch (stacked) or current HEAD (independent).
	if err := ensureBranch(repoDir, branchName, baseBranch); err != nil {
		return nil, fmt.Errorf("create branch %s: %w", branchName, err)
	}

	// Add worktree at the target path, checking out the branch.
	if err := prepareWorktreePath(repoDir, worktreeDir, branchName); err != nil {
		return nil, err
	}
	if worktreeReadyAt(repoDir, worktreeDir, branchName) {
		_ = runGit(worktreeDir, "config", "user.name", "minicode")
		_ = runGit(worktreeDir, "config", "user.email", "minicode@local")
		stripNestedMinicodeInWorktree(worktreeDir)
		return &TaskWorktree{BranchName: branchName, Path: worktreeDir}, nil
	}
	if err := runGit(repoDir, "worktree", "add", worktreeDir, branchName); err != nil {
		if err2 := prepareWorktreePath(repoDir, worktreeDir, branchName); err2 != nil {
			return nil, fmt.Errorf("worktree add %s: %w (cleanup: %v)", worktreeDir, err, err2)
		}
		if err2 := runGit(repoDir, "worktree", "add", worktreeDir, branchName); err2 != nil {
			return nil, fmt.Errorf("worktree add %s: %w", worktreeDir, err2)
		}
	}

	// Configure local git identity so the agent can commit without global git config.
	_ = runGit(worktreeDir, "config", "user.name", "minicode")
	_ = runGit(worktreeDir, "config", "user.email", "minicode@local")
	stripNestedMinicodeInWorktree(worktreeDir)

	return &TaskWorktree{BranchName: branchName, Path: worktreeDir}, nil
}

// stripNestedMinicodeInWorktree removes a nested .minicode directory from a task
// worktree checkout. Task state belongs in the project root, never inside worktrees.
func stripNestedMinicodeInWorktree(worktreeDir string) {
	if !paths.IsTaskWorktreeCheckout(worktreeDir) {
		return
	}
	_ = os.RemoveAll(filepath.Join(worktreeDir, ".minicode"))
}

// RemoveTaskWorktree removes a git worktree and its local branch.
func RemoveTaskWorktree(repoDir string, branchName string) error {
	removeWorktreeDir(repoDir, branchName)
	return DeleteBranch(repoDir, branchName)
}

// DeleteBranch deletes a local branch ref, including broken refs left by crashes
// or interrupted worktree operations. Returns nil if the branch does not exist.
func DeleteBranch(repoDir, branchName string) error {
	if branchName == "" {
		return nil
	}
	ref := "refs/heads/" + branchName

	err := runGit(repoDir, "branch", "-D", branchName)
	if err != nil && !branchNotFound(err) {
		_ = runGit(repoDir, "update-ref", "-d", ref)
	}
	if err := removeLooseRef(repoDir, ref); err != nil {
		return fmt.Errorf("remove ref %s: %w", ref, err)
	}
	removeReflog(repoDir, ref)
	_ = runGit(repoDir, "worktree", "prune")

	if branchRefExists(repoDir, ref) {
		return fmt.Errorf("branch ref still exists after cleanup: %s", branchName)
	}
	return nil
}

func branchNotFound(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "not found") ||
		strings.Contains(msg, "Remote branch") ||
		strings.Contains(msg, "bad ref")
}

func branchRefExists(repoDir, ref string) bool {
	err := runGit(repoDir, "show-ref", "--verify", "--quiet", ref)
	return err == nil
}

// BranchExists reports whether a local branch ref exists.
func BranchExists(repoDir, branchName string) bool {
	if branchName == "" {
		return false
	}
	return branchRefExists(repoDir, "refs/heads/"+branchName)
}

func isBrokenRefError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "reference broken") ||
		strings.Contains(msg, "cannot lock ref") ||
		strings.Contains(msg, "bad object")
}

func removeLooseRef(repoDir, ref string) error {
	rel := strings.TrimPrefix(ref, "refs/")
	path := filepath.Join(repoDir, ".git", filepath.FromSlash(rel))
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func removeReflog(repoDir, ref string) {
	rel := strings.TrimPrefix(ref, "refs/")
	path := filepath.Join(repoDir, ".git", "logs", filepath.FromSlash(rel))
	_ = os.Remove(path)
}

// EnsureLocalBranch makes sure branchName exists as a local git ref.
// If the branch already exists locally it is a no-op; otherwise it attempts
// to fetch it from origin. Returns an error only when neither works.
func EnsureLocalBranch(repoDir, branchName string) error {
	if err := runGit(repoDir, "rev-parse", "--verify", branchName); err == nil {
		return nil
	}
	return runGit(repoDir, "fetch", "origin", branchName+":"+branchName)
}

// CreateChainBranch creates the shared branch for a dependency chain, branching
// from the current HEAD. It is a no-op when the branch already exists.
func CreateChainBranch(repoDir, chainBranch string) error {
	return EnsureChainBranch(repoDir, chainBranch)
}

// EnsureChainBranch makes sure chainBranch exists locally, creating it from HEAD
// when missing. Use before merge so a task whose chain ref was never created at
// start time can still integrate.
func EnsureChainBranch(repoDir, chainBranch string) error {
	if chainBranch == "" {
		return fmt.Errorf("chain branch name is empty")
	}
	
	// ✅ 修复: 如果仓库没有初始提交,先创建一个空提交
	if err := ensureInitialCommit(repoDir); err != nil {
		return fmt.Errorf("ensure initial commit: %w", err)
	}
	
	return ensureBranch(repoDir, chainBranch, "")
}

// MergeTaskBranch merges a completed task branch into the shared chain branch
// using git merge-tree (no checkout). Working trees — including legacy merge
// directories with uncommitted files — are never touched.
func MergeTaskBranch(repoDir, chainBranch, taskBranch, taskTitle string) error {
	if err := EnsureChainBranch(repoDir, chainBranch); err != nil {
		return fmt.Errorf("ensure chain branch %s: %w", chainBranch, err)
	}

	chainTip, err := runGitOutput(repoDir, "rev-parse", chainBranch)
	if err != nil {
		return fmt.Errorf("resolve chain branch %s: %w", chainBranch, err)
	}
	chainTip = strings.TrimSpace(chainTip)

	taskTip, err := runGitOutput(repoDir, "rev-parse", taskBranch)
	if err != nil {
		return fmt.Errorf("resolve task branch %s: %w", taskBranch, err)
	}
	taskTip = strings.TrimSpace(taskTip)

	tree, err := mergeTreeWriteTree(repoDir, chainTip, taskTip)
	if err != nil {
		return fmt.Errorf("merge %s into chain branch: %w", taskBranch, err)
	}

	msg := fmt.Sprintf("merge: 合并任务 %s", taskTitle)
	commit, err := runGitOutput(repoDir, "commit-tree", tree,
		"-p", chainTip, "-p", taskTip, "-m", msg)
	if err != nil {
		return fmt.Errorf("create merge commit: %w", err)
	}
	commit = strings.TrimSpace(commit)
	if err := runGit(repoDir, "update-ref", "refs/heads/"+chainBranch, commit); err != nil {
		return fmt.Errorf("update chain branch %s: %w", chainBranch, err)
	}
	return nil
}

func mergeTreeWriteTree(repoDir, branch1, branch2 string) (string, error) {
	cmd := exec.Command("git", "merge-tree", "--write-tree", branch1, branch2)
	cmd.Dir = repoDir
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		return "", fmt.Errorf("git merge-tree --write-tree %s %s: %s: %w", branch1, branch2, text, err)
	}
	if text == "" {
		return "", fmt.Errorf("git merge-tree returned empty tree")
	}
	return text, nil
}

// ResolveIntegrationTargetBranch picks the branch that receives completed plan
// output: remote default (origin/HEAD), then local main/master, then current branch.
func ResolveIntegrationTargetBranch(ctx context.Context, repoDir string) (string, error) {
	if name := detectDefaultBranch(ctx, repoDir); name != "" && BranchExists(repoDir, name) {
		return name, nil
	}
	for _, name := range []string{"main", "master"} {
		if BranchExists(repoDir, name) {
			return name, nil
		}
	}
	cur := GetCurrentBranch(repoDir)
	if cur != "" && cur != "HEAD" {
		return cur, nil
	}
	return "", fmt.Errorf("could not determine default branch (no main/master and HEAD is detached)")
}

// BranchTipsEqual reports whether two branch refs point at the same commit.
func BranchTipsEqual(repoDir, branch1, branch2 string) bool {
	if branch1 == "" || branch2 == "" {
		return false
	}
	tip1, err := runGitOutput(repoDir, "rev-parse", branch1)
	if err != nil {
		return false
	}
	tip2, err := runGitOutput(repoDir, "rev-parse", branch2)
	if err != nil {
		return false
	}
	return strings.TrimSpace(tip1) == strings.TrimSpace(tip2)
}

// MergeChainIntoHEAD merges chainBranch into the repository default branch, then
// refreshes files on disk so completed plan output is visible under the project directory.
func MergeChainIntoHEAD(repoDir, chainBranch, planTitle string) error {
	return MergeChainIntoDefaultBranch(context.Background(), repoDir, chainBranch, planTitle)
}

// MergeChainIntoDefaultBranch merges chainBranch into ResolveIntegrationTargetBranch.
func MergeChainIntoDefaultBranch(ctx context.Context, repoDir, chainBranch, planTitle string) error {
	if chainBranch == "" {
		return nil
	}
	target, err := ResolveIntegrationTargetBranch(ctx, repoDir)
	if err != nil {
		return err
	}
	if target == chainBranch {
		return syncBranchWorkingTree(repoDir, chainBranch)
	}
	if worktreeHasTrackedChanges(repoDir) {
		return fmt.Errorf("main worktree has uncommitted tracked changes; will not merge %s into %s", chainBranch, target)
	}

	targetTip, err := runGitOutput(repoDir, "rev-parse", target)
	if err != nil {
		return fmt.Errorf("resolve target branch %s: %w", target, err)
	}
	chainTip, err := runGitOutput(repoDir, "rev-parse", chainBranch)
	if err != nil {
		return fmt.Errorf("resolve chain branch %s: %w", chainBranch, err)
	}
	targetTip = strings.TrimSpace(targetTip)
	chainTip = strings.TrimSpace(chainTip)
	if targetTip == chainTip {
		return syncBranchWorkingTree(repoDir, target)
	}

	tree, err := mergeTreeWriteTree(repoDir, targetTip, chainTip)
	if err != nil {
		return fmt.Errorf("merge %s into %s: %w", chainBranch, target, err)
	}

	msg := fmt.Sprintf("merge: plan completed (%s)", planTitle)
	if strings.TrimSpace(planTitle) == "" {
		msg = fmt.Sprintf("merge: integrate %s", chainBranch)
	}
	commit, err := runGitOutput(repoDir, "commit-tree", tree,
		"-p", targetTip, "-p", chainTip, "-m", msg)
	if err != nil {
		return fmt.Errorf("create integration commit: %w", err)
	}
	commit = strings.TrimSpace(commit)
	if err := runGit(repoDir, "update-ref", "refs/heads/"+target, commit); err != nil {
		return fmt.Errorf("update %s: %w", target, err)
	}
	return syncBranchWorkingTree(repoDir, target)
}

// CleanupPlanIntegrationBranches deletes local plan integration branches after
// a successful merge into target. target itself is never deleted.
func CleanupPlanIntegrationBranches(repoDir, target, chainBranch string, taskBranches []string) {
	seen := make(map[string]struct{})
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" || name == target {
			return
		}
		seen[name] = struct{}{}
	}
	add(chainBranch)
	for _, b := range taskBranches {
		add(b)
	}
	for name := range seen {
		if err := DeleteBranch(repoDir, name); err != nil {
			slog.Warn("delete plan integration branch", "branch", name, "dir", repoDir, "err", err)
		}
	}
}

// syncBranchWorkingTree points HEAD at target and materializes project files from
// that branch without touching the minicode state directory (.minicode/).
func syncBranchWorkingTree(repoDir, target string) error {
	if err := paths.EnsureGitignore(repoDir); err != nil {
		return err
	}
	current, curErr := runGitOutput(repoDir, "symbolic-ref", "--quiet", "--short", "HEAD")
	if curErr != nil || strings.TrimSpace(current) != target {
		// Move HEAD only — never run a full branch checkout that can wipe .minicode/.
		if err := runGit(repoDir, "symbolic-ref", "HEAD", "refs/heads/"+target); err != nil {
			return fmt.Errorf("point HEAD at %s: %w", target, err)
		}
	}
	return materializeBranchPaths(repoDir, target)
}

// materializeBranchPaths checks out each path in treeish except .minicode state.
func materializeBranchPaths(repoDir, treeish string) error {
	out, err := runGitOutput(repoDir, "ls-tree", "-r", "--name-only", treeish)
	if err != nil {
		return fmt.Errorf("list tree %s: %w", treeish, err)
	}
	var paths []string
	for _, p := range strings.Split(out, "\n") {
		p = strings.TrimSpace(p)
		if p == "" || isMinicodeStatePath(p) {
			continue
		}
		paths = append(paths, p)
	}
	const chunkSize = 80
	for i := 0; i < len(paths); i += chunkSize {
		end := i + chunkSize
		if end > len(paths) {
			end = len(paths)
		}
		args := append([]string{"checkout", "-f", treeish, "--"}, paths[i:end]...)
		if err := runGit(repoDir, args...); err != nil {
			return fmt.Errorf("checkout paths from %s: %w", treeish, err)
		}
	}
	return nil
}

func isMinicodeStatePath(p string) bool {
	p = filepath.ToSlash(p)
	return p == ".minicode" || strings.HasPrefix(p, ".minicode/")
}

func worktreeHasTrackedChanges(repoDir string) bool {
	out, err := runGitOutput(repoDir, "status", "--porcelain")
	if err != nil {
		return true
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "??") {
			continue
		}
		return true
	}
	return false
}

// RemoveTaskWorktreeKeepBranch removes the worktree directory but keeps the
// branch intact. Use this when there is no remote to push to, so the work
// remains accessible via the branch ref.
func RemoveTaskWorktreeKeepBranch(repoDir string, branchName string) error {
	removeWorktreeDir(repoDir, branchName)
	return nil
}

func removeWorktreeDir(repoDir string, branchName string) {
	worktreeDir := filepath.Join(paths.WorktreesDir(repoDir), branchName)
	forceRemoveWorktree(repoDir, worktreeDir)
	// Clean up any empty parent directories left by the branch name's path
	// separator (e.g., ".minicode/worktrees/task/" after all task/ worktrees
	// are removed). Ignore errors — the directory may not be empty yet.
	_ = os.Remove(filepath.Dir(worktreeDir))
}

// prepareWorktreePath clears stale or orphan worktree directories so git worktree add can succeed.
// If a valid worktree already exists at path on the expected branch, it is left intact.
func prepareWorktreePath(repoDir, worktreeDir, branchName string) error {
	if _, err := os.Stat(worktreeDir); os.IsNotExist(err) {
		_ = runGit(repoDir, "worktree", "prune")
		return nil
	}
	if worktreeReadyAt(repoDir, worktreeDir, branchName) {
		return nil
	}
	forceRemoveWorktree(repoDir, worktreeDir)
	if _, err := os.Stat(worktreeDir); err == nil {
		return fmt.Errorf("worktree path still exists after cleanup: %s", worktreeDir)
	}
	return nil
}

func worktreeReadyAt(repoDir, worktreePath, branchName string) bool {
	if _, err := os.Stat(worktreePath); err != nil {
		return false
	}
	gotBranch, ok := registeredWorktreeBranch(repoDir, worktreePath)
	return ok && gotBranch == branchName
}

func registeredWorktreeBranch(repoDir, worktreePath string) (string, bool) {
	want, err := filepath.Abs(worktreePath)
	if err != nil {
		return "", false
	}
	want = filepath.Clean(want)

	listOut, err := runGitOutput(repoDir, "worktree", "list", "--porcelain")
	if err != nil {
		return "", false
	}

	var currentPath string
	for _, line := range strings.Split(listOut, "\n") {
		if strings.HasPrefix(line, "worktree ") {
			currentPath = strings.TrimPrefix(line, "worktree ")
			continue
		}
		if currentPath != "" && strings.HasPrefix(line, "branch ") {
			abs, err := filepath.Abs(currentPath)
			if err != nil {
				currentPath = ""
				continue
			}
			if filepath.Clean(abs) == want {
				ref := strings.TrimPrefix(line, "branch ")
				return strings.TrimPrefix(ref, "refs/heads/"), true
			}
			currentPath = ""
		}
		if line == "" {
			currentPath = ""
		}
	}
	return "", false
}

func forceRemoveWorktree(repoDir, worktreeDir string) {
	if err := runGit(repoDir, "worktree", "remove", "--force", worktreeDir); err != nil {
		_ = os.RemoveAll(worktreeDir)
		_ = runGit(repoDir, "worktree", "prune")
	}
}

// RemoveWorktreePath force-removes a worktree directory registered at worktreePath.
func RemoveWorktreePath(repoDir, worktreePath string) {
	forceRemoveWorktree(repoDir, worktreePath)
}

// PullRequest holds the result of creating a pull request.
type PullRequest struct {
	URL    string
	Number int
}

// CommitAllChanges stages all changes in worktreeDir and commits them.
// If there is nothing to commit it is a no-op. The commit uses a local
// identity override so it succeeds even when no global git config exists.
func CommitAllChanges(worktreeDir, commitMsg string) error {
	if !paths.IsTaskWorktreeCheckout(worktreeDir) {
		return fmt.Errorf("refusing to auto-commit outside a task worktree: %s", worktreeDir)
	}
	stripNestedMinicodeInWorktree(worktreeDir)
	out, err := runGitOutput(worktreeDir, "status", "--porcelain")
	if err != nil {
		return fmt.Errorf("git status: %w", err)
	}
	if strings.TrimSpace(out) == "" {
		return nil
	}
	if err := runGit(worktreeDir, "add", "-A", "--", ".", ":(exclude).minicode"); err != nil {
		return fmt.Errorf("git add: %w", err)
	}
	// Never stage repo-root .minicode/ — it must stay out of git history.
	if staged, err := runGitOutput(worktreeDir, "diff", "--cached", "--name-only"); err == nil {
		for _, p := range strings.Split(staged, "\n") {
			p = strings.TrimSpace(p)
			if p != "" && isMinicodeStatePath(p) {
				_ = runGit(worktreeDir, "reset", "HEAD", "--", p)
			}
		}
	}
	cmd := exec.Command("git",
		"-c", "user.name=minicode",
		"-c", "user.email=minicode@local",
		"commit", "-m", commitMsg)
	cmd.Dir = worktreeDir
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git commit: %s: %w", string(out), err)
	}
	return nil
}

// PushBranch pushes branchName to origin using ctx for timeout/cancellation.
// Returns false (with nil error) when no remote is configured.
func PushBranch(ctx context.Context, repoDir, branchName string) (bool, error) {
	remote, err := runGitOutput(repoDir, "remote", "get-url", "origin")
	if err != nil || strings.TrimSpace(remote) == "" {
		return false, nil
	}
	out, err := exec.CommandContext(ctx, "git", "-C", repoDir, "push", "origin", branchName).CombinedOutput()
	if err != nil {
		return false, fmt.Errorf("push %s: %s: %w", branchName, string(out), err)
	}
	return true, nil
}

// CreatePR creates a pull request via the gh CLI using ctx for timeout/cancellation.
// It is idempotent: if an open PR already exists for branchName it is returned as-is.
// If baseBranch no longer exists on the remote (e.g. stacked PR was merged and branch
// deleted), it falls back to the repo's default branch automatically.
func CreatePR(ctx context.Context, repoDir, branchName, title, body, baseBranch string) (*PullRequest, error) {
	if _, err := exec.LookPath("gh"); err != nil {
		return nil, fmt.Errorf("gh CLI not found; install from https://cli.github.com to enable automatic PR creation")
	}

	// Return the existing PR instead of failing when one is already open.
	if existing, err := findExistingPR(ctx, repoDir, branchName); err == nil && existing != nil {
		slog.Debug("PR already exists for branch, reusing", "branch", branchName, "pr", existing.URL)
		return existing, nil
	}

	// Verify the requested base branch still exists on the remote before using it.
	// A stacked PR's base is the dependency's branch; if that was merged and deleted
	// we fall back to the repo default so the PR is still created correctly.
	if baseBranch != "" && !remoteRefExists(ctx, repoDir, baseBranch) {
		slog.Warn("stacked PR base branch not found on remote, falling back to default",
			"base", baseBranch)
		baseBranch = ""
	}
	if baseBranch == "" {
		baseBranch = detectDefaultBranch(ctx, repoDir)
	}

	args := []string{
		"pr", "create",
		"--title", title,
		"--body", body,
		"--head", branchName,
	}
	if baseBranch != "" {
		args = append(args, "--base", baseBranch)
	}
	cmd := exec.CommandContext(ctx, "gh", args...)
	cmd.Dir = repoDir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("gh pr create: %s: %w", strings.TrimSpace(string(out)), err)
	}

	// Try to parse the output as the PR URL (old gh versions output just the URL)
	prURL := strings.TrimSpace(string(out))
	if prURL == "" {
		// Fallback: use gh pr view to get the URL (no --json flag for older gh versions)
		viewOut, _ := runGhOutput(ctx, repoDir, "pr", "view", branchName)
		prURL = extractPRURLFromViewOutput(viewOut)
	}

	// Try to extract PR number from URL
	prNumber := 0
	if prURL != "" {
		parts := strings.Split(prURL, "/")
		for i, part := range parts {
			if part == "pull" && i+1 < len(parts) {
				if n, err := fmt.Sscanf(parts[i+1], "%d", &prNumber); n == 1 && err == nil {
					break
				}
			}
		}
	}

	return &PullRequest{URL: prURL, Number: prNumber}, nil
}

// extractPRURLFromViewOutput extracts the PR URL from gh pr view output.
// Older gh versions output plain text URLs, newer versions output JSON.
func extractPRURLFromViewOutput(output string) string {
	// Look for a line that looks like a PR URL
	lines := strings.Split(strings.TrimSpace(output), "\n")
	for _, line := range lines {
		// Trim whitespace and look for URL pattern
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "https://github.com/") {
			// Remove any query parameters
			if idx := strings.Index(line, "?"); idx != -1 {
				line = line[:idx]
			}
			return line
		}
	}
	// If it's just a single line URL, use it
	if strings.HasPrefix(output, "https://github.com/") {
		return strings.TrimSpace(output)
	}
	return ""
}

// findExistingPR returns an open PR for the given head branch, or nil if none exists.
func findExistingPR(ctx context.Context, repoDir, branchName string) (*PullRequest, error) {
	// Try gh pr view first - works if PR already exists for this branch
	viewOut, _ := runGhOutput(ctx, repoDir, "pr", "view", branchName)
	if viewOut != "" {
		url := extractPRURLFromViewOutput(viewOut)
		if url != "" {
			return parsePRFromURL(url), nil
		}
	}
	return nil, fmt.Errorf("no existing PR")
}

// parsePRFromURL creates a PullRequest from a GitHub PR URL.
func parsePRFromURL(url string) *PullRequest {
	pr := &PullRequest{URL: url}
	if url == "" {
		return pr
	}
	parts := strings.Split(url, "/")
	for i, part := range parts {
		if part == "pull" && i+1 < len(parts) {
			if n, err := fmt.Sscanf(parts[i+1], "%d", &pr.Number); n != 1 || err != nil {
				pr.Number = 0
			}
			break
		}
	}
	return pr
}

// remoteRefExists reports whether branchName exists as a branch on origin.
func remoteRefExists(ctx context.Context, repoDir, branchName string) bool {
	out, err := exec.CommandContext(ctx, "git", "-C", repoDir,
		"ls-remote", "--heads", "origin", branchName).Output()
	return err == nil && strings.TrimSpace(string(out)) != ""
}

// detectDefaultBranch returns the default branch of the remote repository.
// It checks the local origin/HEAD symref first (fast, no network), then
// falls back to probing origin for "main" and "master".
func detectDefaultBranch(ctx context.Context, repoDir string) string {
	out, err := runGitOutput(repoDir, "symbolic-ref", "refs/remotes/origin/HEAD")
	if err == nil {
		ref := strings.TrimSpace(out)
		const prefix = "refs/remotes/origin/"
		if strings.HasPrefix(ref, prefix) {
			return ref[len(prefix):]
		}
	}
	for _, name := range []string{"main", "master"} {
		if remoteRefExists(ctx, repoDir, name) {
			return name
		}
	}
	return ""
}

// GetCurrentBranch returns the current git branch name for the given directory.
func GetCurrentBranch(dir string) string {
	out, err := runGitOutput(dir, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// Slugify converts a task title into a URL-safe slug.
func Slugify(title string) string {
	s := strings.ToLower(title)
	s = strings.ReplaceAll(s, " ", "-")
	var b strings.Builder
	for _, ch := range s {
		if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '-' {
			b.WriteRune(ch)
		}
	}
	result := b.String()
	result = strings.Trim(result, "-")
	for strings.Contains(result, "--") {
		result = strings.ReplaceAll(result, "--", "-")
	}
	if len(result) > 40 {
		result = result[:40]
		result = strings.TrimRight(result, "-")
	}
	if result == "" {
		result = "task"
	}
	return result
}

// ensureBranch creates branchName when missing. Broken or stale refs are removed first.
func ensureBranch(repoDir, branchName, baseBranch string) error {
	ref := "refs/heads/" + branchName
	if branchRefExists(repoDir, ref) {
		if err := runGit(repoDir, "rev-parse", "--verify", branchName); err != nil {
			if err := DeleteBranch(repoDir, branchName); err != nil {
				return fmt.Errorf("cleanup broken branch: %w", err)
			}
		} else {
			return nil // valid branch already exists
		}
	}

	var branchErr error
	if baseBranch != "" {
		branchErr = runGit(repoDir, "branch", branchName, baseBranch)
	} else {
		branchErr = runGit(repoDir, "branch", branchName)
	}
	if branchErr == nil {
		return nil
	}
	if strings.Contains(branchErr.Error(), "already exists") {
		return nil
	}
	if isBrokenRefError(branchErr) {
		if err := DeleteBranch(repoDir, branchName); err != nil {
			return fmt.Errorf("cleanup broken branch: %w", err)
		}
		if baseBranch != "" {
			branchErr = runGit(repoDir, "branch", branchName, baseBranch)
		} else {
			branchErr = runGit(repoDir, "branch", branchName)
		}
	}
	return branchErr
}

// ensureRepoHasCommits checks whether the repo has any commits, and creates an
// initial empty commit if not. This is required because git branch and git
// worktree add both need a valid HEAD commit to branch from.
// Callers must hold their git serialization lock before calling this function
// so that concurrent goroutines do not both attempt to create the first commit.
func ensureRepoHasCommits(repoDir string) error {
	out, err := runGitOutput(repoDir, "rev-list", "--count", "HEAD")
	if err == nil && strings.TrimSpace(out) != "0" {
		return nil
	}
	cmd := exec.Command("git", "-c", "user.name=minicode", "-c", "user.email=minicode@local",
		"commit", "--allow-empty", "-m", "Initial commit")
	cmd.Dir = repoDir
	if out, err := cmd.CombinedOutput(); err != nil {
		// A concurrent goroutine may have won the race and already created the
		// commit. Re-check before propagating the error.
		if out2, err2 := runGitOutput(repoDir, "rev-list", "--count", "HEAD"); err2 == nil && strings.TrimSpace(out2) != "0" {
			return nil
		}
		return fmt.Errorf("create initial commit: %s: %w", string(out), err)
	}
	return nil
}

func runGit(dir string, args ...string) error {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("git %s: %s: %w", strings.Join(args, " "), string(out), err)
	}
	return nil
}

func runGitOutput(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	return string(out), err
}

// ensureInitialCommit 确保仓库有初始提交
// 如果仓库刚初始化且没有提交,创建一个空提交以便可以创建分支
func ensureInitialCommit(repoDir string) error {
	// 检查是否有HEAD引用(即是否有提交)
	_, err := runGitOutput(repoDir, "rev-parse", "--verify", "HEAD")
	if err == nil {
		// HEAD存在,说明已经有提交
		return nil
	}
	
	// HEAD不存在,需要创建初始提交
	// 使用git commit --allow-empty创建一个空提交
	err = runGit(repoDir, "commit", "--allow-empty", "-m", "Initial commit")
	if err != nil {
		return fmt.Errorf("create initial commit: %w", err)
	}
	
	return nil
}

func runGhOutput(ctx context.Context, repoDir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "gh", args...)
	cmd.Dir = repoDir
	out, err := cmd.Output()
	return string(out), err
}
