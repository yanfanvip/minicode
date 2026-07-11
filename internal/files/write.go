package files

import (
	"fmt"
	"os"
)

// WriteContent replaces an existing text file within the workspace.
func WriteContent(workspaceRoot, relPath, content string) (*Stat, error) {
	absPath, rel, err := ResolveWorkspacePath(workspaceRoot, relPath)
	if err != nil {
		return nil, err
	}

	info, err := os.Stat(absPath)
	if err != nil {
		return nil, fmt.Errorf("stat: %w", err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("%s is a directory", rel)
	}
	if info.Size() > MaxReadBytes {
		return nil, fmt.Errorf("%s exceeds maximum editable size", rel)
	}
	if binary, err := detectBinaryFile(absPath); err != nil {
		return nil, err
	} else if binary {
		return nil, fmt.Errorf("%s is a binary file", rel)
	}

	if err := os.WriteFile(absPath, []byte(content), info.Mode().Perm()); err != nil {
		return nil, fmt.Errorf("write file: %w", err)
	}
	return StatFile(workspaceRoot, rel)
}
