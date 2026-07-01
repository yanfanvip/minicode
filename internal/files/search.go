package files

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const defaultSearchLimit = 50

// SearchFiles walks the workspace and returns file paths whose basename contains q (case-insensitive).
func SearchFiles(workspaceRoot, q string, limit int) ([]Entry, error) {
	q = strings.TrimSpace(strings.ToLower(q))
	if q == "" {
		return nil, fmt.Errorf("search query is required")
	}
	if limit <= 0 {
		limit = defaultSearchLimit
	}

	workspaceRoot = filepath.Clean(workspaceRoot)
	var results []Entry

	err := filepath.WalkDir(workspaceRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != workspaceRoot && IsNonExpandableDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}

		name := strings.ToLower(d.Name())
		if !strings.Contains(name, q) {
			return nil
		}

		rel, err := filepath.Rel(workspaceRoot, path)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)

		info, infoErr := d.Info()
		var size int64
		if infoErr == nil {
			size = info.Size()
		}

		results = append(results, Entry{
			Name:       d.Name(),
			Path:       rel,
			IsDir:      false,
			Size:       size,
			Expandable: false,
		})
		if len(results) >= limit {
			return filepath.SkipAll
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("search: %w", err)
	}
	return results, nil
}
