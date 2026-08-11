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

// resolveDestinationPath resolves a destination path within the workspace without
// requiring the path to exist on disk. It performs the same security checks as
// ResolveWorkspacePath (path traversal, escapes) but skips the symlink evaluation
// that requires the file to exist.
func resolveDestinationPath(workspaceRoot, relPath string) (absPath, rel string, err error) {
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

	// Verify the resolved path is within the workspace using Clean + string check.
	// We intentionally skip EvalSymlinks because the destination may not exist yet.
	cleaned := filepath.Clean(joined)
	if !strings.HasPrefix(cleaned, workspaceRoot+string(filepath.Separator)) && cleaned != workspaceRoot {
		return "", "", fmt.Errorf("path escapes workspace")
	}

	relToRoot, err := filepath.Rel(workspaceRoot, cleaned)
	if err != nil {
		return "", "", fmt.Errorf("resolve path: %w", err)
	}
	rel = filepath.ToSlash(relToRoot)
	if rel == "." {
		rel = ""
	}
	return cleaned, rel, nil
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
