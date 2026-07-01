package files

import (
	"fmt"
	"os"
	"strings"
)

// ReadContent reads a text file with line-based pagination.
// Files larger than ConfirmPreviewBytes require confirmed=true to return content.
func ReadContent(workspaceRoot, relPath string, offset, limit int, confirmed bool) (*Content, error) {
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

	size := info.Size()
	result := &Content{
		Path:     rel,
		Language: LanguageFromPath(rel),
		Size:     size,
		Offset:   offset,
		ModTime:  info.ModTime().UnixMilli(),
	}

	if size > MaxReadBytes {
		result.TooLarge = true
		if binary, berr := detectBinaryFile(absPath); berr == nil {
			result.Binary = binary
		}
		return result, nil
	}

	if binary, err := detectBinaryFile(absPath); err != nil {
		return nil, err
	} else if binary {
		result.Binary = true
		return result, nil
	}

	if size > ConfirmPreviewBytes && !confirmed {
		result.NeedsConfirm = true
		return result, nil
	}

	data, err := os.ReadFile(absPath)
	if err != nil {
		return nil, fmt.Errorf("read file: %w", err)
	}

	if offset < 0 {
		offset = 0
	}

	lines := strings.Split(string(data), "\n")
	result.TotalLines = len(lines)

	end := len(lines)
	if limit > 0 {
		end = offset + limit
		if end < len(lines) {
			result.Truncated = true
		} else {
			end = len(lines)
		}
	}
	if offset > len(lines) {
		offset = len(lines)
	}

	result.Offset = offset
	result.Limit = limit
	if limit <= 0 {
		result.Limit = len(lines) - offset
	}
	result.Content = strings.Join(lines[offset:end], "\n")
	return result, nil
}
