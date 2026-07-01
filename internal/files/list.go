package files

import (
	"fmt"
	"os"
	"sort"
)

// ListEntries returns immediate children of relPath within workspaceRoot.
func ListEntries(workspaceRoot, relPath string) ([]Entry, error) {
	absPath, rel, err := ResolveWorkspacePath(workspaceRoot, relPath)
	if err != nil {
		return nil, err
	}

	info, err := os.Stat(absPath)
	if err != nil {
		return nil, fmt.Errorf("stat: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", rel)
	}

	dirEntries, err := os.ReadDir(absPath)
	if err != nil {
		return nil, fmt.Errorf("read dir: %w", err)
	}

	sort.Slice(dirEntries, func(i, j int) bool {
		di, dj := dirEntries[i].IsDir(), dirEntries[j].IsDir()
		if di != dj {
			return di
		}
		return dirEntries[i].Name() < dirEntries[j].Name()
	})

	out := make([]Entry, 0, len(dirEntries))
	for _, e := range dirEntries {
		name := e.Name()
		childRel := name
		if rel != "" {
			childRel = rel + "/" + name
		}

		entry := Entry{
			Name:  name,
			Path:  childRel,
			IsDir: e.IsDir(),
		}

		if e.IsDir() {
			entry.Expandable = !IsNonExpandableDir(name)
		} else if info, err := e.Info(); err == nil {
			entry.Size = info.Size()
		}

		out = append(out, entry)
	}
	return out, nil
}
