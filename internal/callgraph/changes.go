package callgraph

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// ChangedSourceFiles returns project-relative source file paths modified since the
// given time. Prefer git when available; otherwise fall back to mtime scan.
func ChangedSourceFiles(root string, since time.Time) ([]string, error) {
	if files, err := gitChangedSourceFiles(root); err == nil {
		return files, nil
	}
	return recentlyModifiedSourceFiles(root, since)
}

func gitChangedSourceFiles(root string) ([]string, error) {
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		return nil, err
	}

	seen := make(map[string]struct{})
	var out []string
	add := func(rel string) {
		rel = filepath.ToSlash(strings.TrimSpace(rel))
		if rel == "" {
			return
		}
		if _, ok := seen[rel]; ok {
			return
		}
		if !IsSourceFile(filepath.Join(root, rel)) {
			return
		}
		seen[rel] = struct{}{}
		out = append(out, rel)
	}

	cmds := [][]string{
		{"git", "-C", root, "diff", "--name-only"},
		{"git", "-C", root, "diff", "--name-only", "--cached"},
		{"git", "-C", root, "ls-files", "--others", "--exclude-standard"},
	}
	for _, args := range cmds {
		outBytes, err := exec.Command(args[0], args[1:]...).Output()
		if err != nil {
			return nil, err
		}
		for _, line := range strings.Split(string(outBytes), "\n") {
			add(line)
		}
	}
	return out, nil
}

func recentlyModifiedSourceFiles(root string, since time.Time) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != root {
				if _, skip := skipDirs[d.Name()]; skip {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if !IsSourceFile(path) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if info.ModTime().Before(since) {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	return files, err
}

// SyncChangedSourceFiles re-parses all changed source files under root since since.
func SyncChangedSourceFiles(store *Store, root string, since time.Time) (int, error) {
	if store == nil {
		return 0, nil
	}
	files, err := ChangedSourceFiles(root, since)
	if err != nil {
		return 0, err
	}
	synced := 0
	for _, rel := range files {
		if err := SyncFileIfSource(store, root, rel); err != nil {
			return synced, err
		}
		synced++
	}
	return synced, nil
}
