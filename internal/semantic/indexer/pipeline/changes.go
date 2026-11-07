package pipeline

import (
	"io/fs"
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
//
// The walk reads file info (DirEntry.Info()) during traversal so that stat and
// language detection happen in a single pass over the filesystem, avoiding the
// former two-pass approach (WalkDir + separate os.Stat for every file).
func DetectChanges(index *semindex.Store, directory string) (*FileChanges, error) {
	if index == nil {
		return &FileChanges{}, nil
	}

	indexed, err := index.LoadIndexedFiles(directory)
	if err != nil {
		return nil, err
	}

	// F-3: Pre-compute the oldest mtime per directory from indexed files.
	// This allows skipping entire unchanged directory subtrees during the walk.
	indexedOldestMtime := map[string]int64{} // dirRel → oldest mtime
	for rel, mtime := range indexed {
		dir := filepath.Dir(rel)
		if dir == "." {
			continue
		}
		dir = filepath.ToSlash(dir)
		if cur, ok := indexedOldestMtime[dir]; !ok || mtime < cur {
			indexedOldestMtime[dir] = mtime
		}
	}

	// Single-pass walk: collect source files AND their mtimes in one traversal
	// instead of CollectSourceFiles + separate os.Stat per file.
	// F-3: Skip directories whose mtime matches the oldest indexed mtime in them,
	// avoiding deep walks into unchanged subtrees.
	type onDiskFile struct {
		rel   string
		mtime int64
	}
	var diskFiles []onDiskFile
	err = filepath.WalkDir(directory, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != directory {
				if _, skip := callgraph.SkipDirs()[d.Name()]; skip {
					return filepath.SkipDir
				}
				// F-3: If the directory mtime is older than the oldest indexed
				// file mtime in it, skip the entire subtree. This is a heuristic:
				// if no file in the directory was modified after the last index,
				// there's nothing new to detect.
				if info, serr := d.Info(); serr == nil {
					dirMtime := info.ModTime().UnixMilli()
					dirRel, _ := filepath.Rel(directory, path)
					dirRel = filepath.ToSlash(dirRel)
					if oldestIndexed, ok := indexedOldestMtime[dirRel]; ok && dirMtime < oldestIndexed {
						return filepath.SkipDir
					}
				}
			}
			return nil
		}
		if !callgraph.IsSourceFile(path) {
			return nil
		}
		rel, rerr := filepath.Rel(directory, path)
		if rerr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)

		var mtime int64
		if info, serr := d.Info(); serr == nil {
			mtime = info.ModTime().UnixMilli()
		}
		diskFiles = append(diskFiles, onDiskFile{rel: rel, mtime: mtime})
		return nil
	})
	if err != nil {
		return nil, err
	}

	changes := &FileChanges{}
	onDisk := make(map[string]struct{}, len(diskFiles))
	for _, df := range diskFiles {
		onDisk[df.rel] = struct{}{}

		indexedMtime, known := indexed[df.rel]
		if !known {
			changes.Added = append(changes.Added, df.rel)
		} else if df.mtime != indexedMtime {
			changes.Modified = append(changes.Modified, df.rel)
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
