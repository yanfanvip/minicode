package tool

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const defaultFilesystemTreeMaxDepth = 3

// nonExpandableDirNames are large or irrelevant dirs — listed but not recursed into.
var nonExpandableDirNames = map[string]struct{}{
	".git":         {},
	".minicode":    {},
	"node_modules": {},
	"vendor":       {},
	"dist":         {},
	"build":        {},
	"__pycache__":  {},
}

func formatFilesystemTree(rootPath string, maxDepth int) (string, error) {
	info, err := os.Stat(rootPath)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s is not a directory", rootPath)
	}

	var sb strings.Builder
	truncated := false
	sb.WriteString("| ")
	sb.WriteString(filepath.Base(rootPath))
	sb.WriteByte('\n')
	if err := writeFilesystemTreeNodes(&sb, rootPath, 1, maxDepth, &truncated); err != nil {
		return "", err
	}
	if truncated && maxDepth > 0 {
		sb.WriteString(fmt.Sprintf("(Tree truncated at depth %d — use max_depth=0 for full listing)\n", maxDepth))
	}
	return strings.TrimRight(sb.String(), "\n") + "\n", nil
}

func writeFilesystemTreeNodes(sb *strings.Builder, dirPath string, depth, maxDepth int, truncated *bool) error {
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return err
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})

	var files, dirs []os.DirEntry
	for _, e := range entries {
		if e.IsDir() {
			dirs = append(dirs, e)
		} else {
			files = append(files, e)
		}
	}

	for _, e := range files {
		if maxDepth > 0 && depth >= maxDepth {
			*truncated = true
			continue
		}
		sb.WriteString(treeLinePrefix(depth))
		sb.WriteString(e.Name())
		sb.WriteByte('\n')
	}

	for _, e := range dirs {
		name := e.Name()
		sb.WriteString(treeLinePrefix(depth))
		sb.WriteString(name)
		sb.WriteByte('/')
		sb.WriteByte('\n')

		if maxDepth > 0 && depth >= maxDepth {
			*truncated = true
			continue
		}
		if _, skip := nonExpandableDirNames[name]; skip {
			continue
		}
		childPath := filepath.Join(dirPath, name)
		if err := writeFilesystemTreeNodes(sb, childPath, depth+1, maxDepth, truncated); err != nil {
			return err
		}
	}
	return nil
}
