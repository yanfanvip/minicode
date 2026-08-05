package pipeline

import (
	"os"
	"path/filepath"
	"sort"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	semindex "github.com/prasenjeet-symon/minicode/internal/semantic/index"
)

// FileChanges is the difference between the source tree on disk and what the index
// has recorded.
type FileChanges struct {
	// Added are source files the index has never seen.
	Added []string
	// Modified are files whose mtime is newer than when they were indexed.
	Modified []string
	// Removed are files the index still holds that are no longer on disk — or are no
	// longer source files, which for the index is the same thing.
	Removed []string
}

// Total is how many files need work.
func (c FileChanges) Total() int { return len(c.Added) + len(c.Modified) + len(c.Removed) }

// Stale returns the files to re-extract, added and modified together.
func (c FileChanges) Stale() []string {
	out := make([]string, 0, len(c.Added)+len(c.Modified))
	out = append(out, c.Added...)
	out = append(out, c.Modified...)
	sort.Strings(out)
	return out
}

// DetectChanges compares the source tree under directory against the index.
//
// The comparison is against the mtime recorded for each indexed file, not against
// git status. Git only knows what differs from HEAD, which misses everything already
// committed — a pull, a branch switch, or the agent's own commit all leave the index
// stale while git reports a clean tree.
//
// Inequality rather than "newer": restoring an older revision of a file moves its
// mtime backwards, and the index is just as wrong then.
func DetectChanges(index *semindex.Store, directory string) (*FileChanges, error) {
	if index == nil {
		return &FileChanges{}, nil
	}

	indexed, err := index.LoadIndexedFiles(directory)
	if err != nil {
		return nil, err
	}

	files, err := callgraph.CollectSourceFiles(directory)
	if err != nil {
		return nil, err
	}

	changes := &FileChanges{}
	onDisk := make(map[string]struct{}, len(files))
	for _, abs := range files {
		rel, err := filepath.Rel(directory, abs)
		if err != nil {
			continue
		}
		rel = filepath.ToSlash(rel)
		onDisk[rel] = struct{}{}

		indexedMtime, known := indexed[rel]
		if !known {
			changes.Added = append(changes.Added, rel)
			continue
		}
		info, err := os.Stat(abs)
		if err != nil {
			// Vanished between the walk and here; the next run will see it as removed.
			continue
		}
		if info.ModTime().UnixMilli() != indexedMtime {
			changes.Modified = append(changes.Modified, rel)
		}
	}

	for rel := range indexed {
		if _, still := onDisk[rel]; !still {
			changes.Removed = append(changes.Removed, rel)
		}
	}

	// Map iteration produced Removed, and the walk produced the rest; sorting makes
	// the reported set and the order of work reproducible.
	sort.Strings(changes.Added)
	sort.Strings(changes.Modified)
	sort.Strings(changes.Removed)
	return changes, nil
}
