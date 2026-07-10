package tool

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/paths"
)

const minicodeStateErr = "cannot modify .minicode/: it is managed by minicode and must not exist inside task worktrees"

// ResolveSessionPath resolves path against sessionDir when relative.
func ResolveSessionPath(sessionDir, path string) string {
	return ResolveWorkspacePath(sessionDir, "", path)
}

// ResolveWorkspacePath resolves workspace prompt files against projectDir.
func ResolveWorkspacePath(sessionDir, projectDir, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	if paths.IsWorkspacePromptRelPath(path) {
		root := projectDir
		if root == "" {
			root = sessionDir
		}
		return filepath.Clean(filepath.Join(root, path))
	}
	return filepath.Clean(filepath.Join(sessionDir, path))
}

// GuardWritablePath rejects writes to minicode-managed state directories.
func GuardWritablePath(sessionDir, projectDir, absPath string) error {
	absPath = filepath.Clean(absPath)
	sessionDir = filepath.Clean(sessionDir)

	stateRoot := paths.StateRoot(sessionDir)
	if projectDir != "" {
		stateRoot = paths.StateRoot(projectDir)
	}
	if paths.IsAgentWritableStateFile(stateRoot, absPath) {
		return nil
	}

	nested := filepath.Join(sessionDir, ".minicode")
	if underDir(absPath, nested) {
		return fmt.Errorf("%s", minicodeStateErr)
	}

	if isProtectedStatePath(stateRoot, absPath) {
		return fmt.Errorf("%s", minicodeStateErr)
	}
	return nil
}

// isProtectedStatePath reports whether absPath is under workspace state that
// agents must not modify. Paths under worktrees/ and chain-merges/ are allowed
// because task checkouts live there.
func isProtectedStatePath(stateRoot, absPath string) bool {
	if !underDir(absPath, stateRoot) && absPath != stateRoot {
		return false
	}
	rel, err := filepath.Rel(stateRoot, absPath)
	if err != nil {
		return true
	}
	rel = filepath.ToSlash(rel)
	if rel == "." {
		return true
	}
	if strings.HasPrefix(rel, "worktrees/") || strings.HasPrefix(rel, "chain-merges/") {
		return false
	}
	return true
}

// StripNestedMinicodeInSession removes a nested .minicode directory from a session
// checkout (e.g. after bash commands that may recreate it).
func StripNestedMinicodeInSession(sessionDir string) {
	if sessionDir == "" || !paths.IsTaskWorktreeCheckout(sessionDir) {
		return
	}
	_ = os.RemoveAll(filepath.Join(sessionDir, ".minicode"))
}

func underDir(path, dir string) bool {
	if path == dir {
		return true
	}
	sep := string(filepath.Separator)
	return strings.HasPrefix(path, dir+sep)
}
