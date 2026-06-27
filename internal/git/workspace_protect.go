package git

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/paths"
)

// ProtectMinicodeState runs when a workspace is opened: always ensure .gitignore
// lists .minicode/, and when git is available in a repository, stop tracking any
// .minicode paths without touching files on disk.
func ProtectMinicodeState(workspace string) error {
	workspace = strings.TrimSpace(workspace)
	if workspace == "" {
		return fmt.Errorf("workspace path required")
	}
	if err := paths.EnsureGitignore(workspace); err != nil {
		return fmt.Errorf("ensure gitignore: %w", err)
	}
	if !GitAvailable() {
		return nil
	}
	if !IsGitRepository(workspace) {
		return nil
	}
	return untrackMinicodeState(workspace)
}

// GitAvailable reports whether the git executable is on PATH.
func GitAvailable() bool {
	_, err := exec.LookPath("git")
	return err == nil
}

// IsGitRepository reports whether dir is inside a git work tree.
func IsGitRepository(dir string) bool {
	if dir == "" {
		return false
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		return true
	}
	if !GitAvailable() {
		return false
	}
	out, err := runGitOutput(dir, "rev-parse", "--is-inside-work-tree")
	return err == nil && strings.TrimSpace(out) == "true"
}

func untrackMinicodeState(repoDir string) error {
	tracked, err := runGitOutput(repoDir, "ls-files", "--cached", "--", ".minicode", ".minicode/")
	if err != nil {
		if isGitNotAvailable(err) || isNotARepository(err) {
			return nil
		}
		return fmt.Errorf("list tracked .minicode paths: %w", err)
	}
	if strings.TrimSpace(tracked) == "" {
		return nil
	}

	if err := runGit(repoDir, "rm", "-r", "--cached", "--ignore-unmatch", "-f", ".minicode"); err != nil {
		if isGitNotAvailable(err) || isNotARepository(err) {
			return nil
		}
		return fmt.Errorf("untrack .minicode: %w", err)
	}

	staged, err := runGitOutput(repoDir, "diff", "--cached", "--name-only")
	if err != nil {
		slog.Warn("minicode git protect: could not inspect staged changes", "dir", repoDir, "err", err)
		return nil
	}
	if strings.TrimSpace(staged) == "" {
		return nil
	}
	if !allPathsUnderMinicode(staged) {
		slog.Warn("minicode git protect: .minicode was untracked from index; other staged changes remain — commit when ready",
			"dir", repoDir)
		return nil
	}

	if err := commitUntrackMinicode(repoDir); err != nil {
		slog.Warn("minicode git protect: untracked .minicode but could not commit", "dir", repoDir, "err", err)
	}
	return nil
}

func allPathsUnderMinicode(nameList string) bool {
	for _, p := range strings.Split(nameList, "\n") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if !isMinicodeStatePath(p) {
			return false
		}
	}
	return true
}

func commitUntrackMinicode(repoDir string) error {
	cmd := exec.Command("git",
		"-c", "user.name=minicode",
		"-c", "user.email=minicode@local",
		"commit", "-m", "chore: stop tracking .minicode state")
	cmd.Dir = repoDir
	out, err := cmd.CombinedOutput()
	if err != nil {
		text := strings.TrimSpace(string(out))
		if strings.Contains(text, "nothing to commit") {
			return nil
		}
		return fmt.Errorf("git commit: %s: %w", text, err)
	}
	slog.Info("committed untrack .minicode", "dir", repoDir)
	return nil
}

func isGitNotAvailable(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, exec.ErrNotFound) {
		return true
	}
	return strings.Contains(err.Error(), "executable file not found") ||
		strings.Contains(err.Error(), "not found in %PATH%")
}

func isNotARepository(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "not a git repository") ||
		strings.Contains(msg, "Not a git repository")
}
