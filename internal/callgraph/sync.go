package callgraph

import (
	"path/filepath"
)

// SyncFileIfSource re-parses filePath when it is a supported source file.
// Non-source paths are ignored without error.
func SyncFileIfSource(store *Store, directory, filePath string) error {
	if store == nil {
		return nil
	}
	absPath := filePath
	if !filepath.IsAbs(absPath) {
		absPath = filepath.Join(directory, filePath)
	}
	if !IsSourceFile(absPath) {
		return nil
	}
	rel := filePath
	if filepath.IsAbs(filePath) {
		var err error
		rel, err = filepath.Rel(directory, absPath)
		if err != nil {
			rel = filepath.Base(absPath)
		}
	}
	return SyncFile(store, directory, rel)
}
