package files

import (
	"fmt"
	"path/filepath"
	"strings"
)

// ResolveWorkspacePath resolves relPath against workspaceRoot and ensures the result
// stays within the workspace. Returns cleaned absolute path and normalized relative path
// using forward slashes.
func ResolveWorkspacePath(workspaceRoot, relPath string) (absPath, rel string, err error) {
	workspaceRoot = filepath.Clean(workspaceRoot)
	if workspaceRoot == "" {
		return "", "", fmt.Errorf("workspace root is empty")
	}

	relPath = strings.TrimSpace(relPath)
	relPath = filepath.ToSlash(relPath)
	relPath = strings.Trim(relPath, "/")

	if relPath != "" {
		if strings.Contains(relPath, "..") {
			return "", "", fmt.Errorf("path traversal not allowed")
		}
	}

	var joined string
	if relPath == "" {
		joined = workspaceRoot
	} else {
		joined = filepath.Clean(filepath.Join(workspaceRoot, filepath.FromSlash(relPath)))
	}

	relToRoot, err := filepath.Rel(workspaceRoot, joined)
	if err != nil {
		return "", "", fmt.Errorf("resolve path: %w", err)
	}
	if relToRoot == ".." || strings.HasPrefix(relToRoot, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf("path escapes workspace")
	}

	rel = filepath.ToSlash(relToRoot)
	if rel == "." {
		rel = ""
	}

	if err := ensureResolvedWithinWorkspace(workspaceRoot, joined); err != nil {
		return "", "", err
	}
	return joined, rel, nil
}

// ensureResolvedWithinWorkspace rejects paths that escape the workspace via symlinks.
func ensureResolvedWithinWorkspace(workspaceRoot, absPath string) error {
	rootReal, err := filepath.EvalSymlinks(workspaceRoot)
	if err != nil {
		return fmt.Errorf("resolve workspace: %w", err)
	}
	pathReal, err := filepath.EvalSymlinks(absPath)
	if err != nil {
		return fmt.Errorf("resolve path: %w", err)
	}
	rel, err := filepath.Rel(rootReal, pathReal)
	if err != nil {
		return fmt.Errorf("resolve path: %w", err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("path escapes workspace")
	}
	return nil
}
