package files

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// DeleteEntry removes a file or empty directory at relPath within the workspace.
// It rejects protected paths (.minicode) and the workspace root itself.
func DeleteEntry(workspaceRoot, relPath string) error {
	absPath, rel, err := ResolveWorkspacePath(workspaceRoot, relPath)
	if err != nil {
		return err
	}
	if rel == "" || rel == "." {
		return fmt.Errorf("cannot delete workspace root")
	}
	if isProtectedPath(rel) {
		return fmt.Errorf("%s is protected and cannot be deleted", rel)
	}

	info, err := os.Stat(absPath)
	if err != nil {
		return fmt.Errorf("stat: %w", err)
	}
	if info.IsDir() {
		entries, err := os.ReadDir(absPath)
		if err != nil {
			return fmt.Errorf("read dir: %w", err)
		}
		if len(entries) > 0 {
			return fmt.Errorf("directory %s is not empty (%d items)", rel, len(entries))
		}
		return os.Remove(absPath)
	}
	return os.Remove(absPath)
}

// MoveEntry moves/renames a file or directory from srcPath to dstPath within the
// workspace. Both paths are resolved against the workspace root. The destination's
// parent directory must already exist.
func MoveEntry(workspaceRoot, srcPath, dstPath string) error {
	srcAbs, srcRel, err := ResolveWorkspacePath(workspaceRoot, srcPath)
	if err != nil {
		return fmt.Errorf("resolve source: %w", err)
	}
	if srcRel == "" || srcRel == "." {
		return fmt.Errorf("cannot move workspace root")
	}
	if isProtectedPath(srcRel) {
		return fmt.Errorf("%s is protected and cannot be moved", srcRel)
	}

	dstAbs, dstRel, err := resolveDestinationPath(workspaceRoot, dstPath)
	if err != nil {
		return fmt.Errorf("resolve destination: %w", err)
	}
	if dstRel == "" || dstRel == "." {
		return fmt.Errorf("cannot move to workspace root")
	}
	if isProtectedPath(dstRel) {
		return fmt.Errorf("%s is a protected path", dstRel)
	}

	if _, err := os.Stat(srcAbs); err != nil {
		return fmt.Errorf("source not found: %w", err)
	}

	// Ensure destination parent exists.
	dstParent := filepath.Dir(dstAbs)
	if err := os.MkdirAll(dstParent, 0o755); err != nil {
		return fmt.Errorf("create destination directory: %w", err)
	}

	// Reject if destination already exists.
	if _, err := os.Stat(dstAbs); err == nil {
		return fmt.Errorf("destination %s already exists", dstRel)
	}

	if err := os.Rename(srcAbs, dstAbs); err != nil {
		return fmt.Errorf("move: %w", err)
	}
	return nil
}

// isProtectedPath reports whether a relative path should be forbidden from
// deletion or move operations in the file explorer UI.
func isProtectedPath(rel string) bool {
	if rel == ".minicode" || strings.HasPrefix(rel, ".minicode/") {
		return true
	}
	return false
}
