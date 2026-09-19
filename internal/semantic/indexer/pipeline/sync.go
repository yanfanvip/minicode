package pipeline

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	semindex "github.com/prasenjeet-symon/minicode/internal/semantic/index"
	"github.com/prasenjeet-symon/minicode/internal/semantic/indexer/treesitter"
)

// SyncResult summarizes an incremental sync.
type SyncResult struct {
	FilesSynced    int
	FilesRemoved   int
	SymbolsWritten int
	CallsWritten   int
	Errors         []string
}

// SyncChanged brings the index up to date with the source tree without rebuilding
// it. What counts as changed is decided by DetectChanges.
func (p *Pipeline) SyncChanged(ctx context.Context, directory string) (*SyncResult, *FileChanges, error) {
	changes, err := DetectChanges(p.Index, directory)
	if err != nil {
		return nil, nil, err
	}
	res, err := p.applySync(ctx, directory, changes.Stale(), changes.Removed)
	if err != nil {
		return nil, changes, err
	}
	return res, changes, nil
}

// SyncFiles re-indexes the given files. Paths may be absolute or relative to
// directory; anything that is not a source file is skipped.
//
// Batching matters beyond the transaction count: resolution needs one lookup table
// per workspace, not per file, and every file in the batch has to have its symbols
// written before any of them resolves — otherwise a call into a symbol that another
// file in the same batch just introduced silently finds nothing.
func (p *Pipeline) SyncFiles(ctx context.Context, directory string, paths []string) (*SyncResult, error) {
	return p.applySync(ctx, directory, paths, nil)
}

// ForgetFiles removes every trace of the given files from the index.
func (p *Pipeline) ForgetFiles(ctx context.Context, directory string, paths []string) (*SyncResult, error) {
	return p.applySync(ctx, directory, nil, paths)
}

func (p *Pipeline) applySync(ctx context.Context, directory string, stale, removed []string) (*SyncResult, error) {
	result := &SyncResult{}
	if p.Index == nil {
		// Legacy-only workspace: the callgraph store still has a per-file path.
		if p.Legacy != nil {
			for _, rel := range append(append([]string{}, stale...), removed...) {
				if err := callgraph.SyncFileIfSource(p.Legacy, directory, rel); err != nil {
					return result, err
				}
				result.FilesSynced++
			}
		}
		return result, nil
	}

	staleRels := p.sourceRelPaths(directory, stale)
	removedRels := normalizeRelPaths(directory, removed)

	// Paths listed as stale may already be gone (deleted worktree, race with rm).
	// Treat them as removals so we forget index facts instead of failing extract.
	existing, missing := partitionExistingRels(directory, staleRels)
	if len(missing) > 0 {
		removedRels = mergeUniqueRels(removedRels, missing)
	}
	staleRels = existing

	if err := p.forget(directory, removedRels); err != nil {
		return result, err
	}
	result.FilesRemoved = len(removedRels)

	if len(staleRels) == 0 {
		return result, nil
	}
	if ctx.Err() != nil {
		return result, ctx.Err()
	}

	// Stat before reading. The recorded mtime has to describe the content extraction
	// is about to see, so that a write arriving mid-sync leaves a mismatch for the
	// next check rather than being masked by a timestamp taken afterwards.
	stamps := statFiles(directory, staleRels)

	// Old facts go before new ones are written: extraction produces a fresh view of
	// each file, and a symbol that was deleted from the source has to disappear
	// rather than linger with its stale line number.
	for _, rel := range staleRels {
		if err := p.deleteFileFacts(directory, rel); err != nil {
			return result, err
		}
	}

	extracted, langs, errs := p.extractFiles(ctx, directory, staleRels)
	result.Errors = errs
	if len(extracted) == 0 {
		// Nothing parsed, but the files were still visited; recording that keeps them
		// from being reported stale forever.
		if err := p.Index.MarkFilesIndexed(directory, stamps); err != nil {
			return result, err
		}
		return result, nil
	}

	for i, fs := range extracted {
		syms, imps := treesitter.FileToRecords(directory, langs[i], fs)
		if err := p.Index.UpsertSymbolsBatch(syms); err != nil {
			return result, err
		}
		if err := p.Index.UpsertImportsBatch(imps); err != nil {
			return result, err
		}
		result.SymbolsWritten += len(syms)
	}

	// Built once for the whole batch. Per file this was three workspace-wide queries
	// plus a scope lookup, so a hundred changed files meant four hundred of them.
	resolver, err := p.batchResolver(directory, extracted)
	if err != nil {
		return result, err
	}
	var calls []semindex.CallRecord
	for _, fs := range extracted {
		calls = append(calls, resolver.Resolve(directory, fs)...)
	}
	if err := p.Index.UpsertCallsBatch(calls); err != nil {
		return result, err
	}
	result.CallsWritten = len(calls)

	if p.Legacy != nil {
		b := callgraph.NewBuilder(p.Legacy, directory)
		if _, err := b.IngestFiles(extracted); err != nil {
			return result, err
		}
	}

	if err := p.Index.MarkFilesIndexed(directory, stamps); err != nil {
		return result, err
	}
	result.FilesSynced = len(extracted)
	return result, nil
}

// batchResolver loads the resolution tables once for every file in the batch.
func (p *Pipeline) batchResolver(directory string, extracted []*callgraph.FileSymbols) (*treesitter.SymbolResolver, error) {
	pkgSet := map[string]struct{}{}
	nameSet := map[string]struct{}{}
	for _, fs := range extracted {
		packages, names := treesitter.ResolutionScope(fs)
		for _, p := range packages {
			pkgSet[p] = struct{}{}
		}
		for _, n := range names {
			nameSet[n] = struct{}{}
		}
	}
	symMap, err := p.Index.LoadSymbolMapForRefs(directory, sortedKeys(pkgSet), sortedKeys(nameSet))
	if err != nil {
		return nil, err
	}
	resolver := treesitter.NewSymbolResolver(symMap)
	if pkgDirs, err := p.Index.LoadPackageDirs(directory); err == nil {
		resolver.SetPackageDirs(pkgDirs)
	}
	if pkgImports, err := p.Index.LoadPackageImports(directory); err == nil {
		resolver.SetPackageImports(pkgImports)
	}
	if memberTypes, err := p.Index.LoadMemberTypes(directory); err == nil {
		resolver.SetMemberTypes(memberTypes)
	}
	return resolver, nil
}

// extractFiles parses the batch in parallel and returns the results in the input's
// order, so a sync is reproducible the way a full build is.
func (p *Pipeline) extractFiles(ctx context.Context, directory string, rels []string) ([]*callgraph.FileSymbols, []string, []string) {
	type slot struct {
		fs   *callgraph.FileSymbols
		lang string
		err  error
	}
	slots := make([]slot, len(rels))

	workers := p.Workers
	if workers < 1 {
		workers = 1
	}
	// Cap workers to batch size: no point spawning 8 goroutines for 1 file.
	if workers > len(rels) {
		workers = len(rels)
	}
	jobs := make(chan int)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				if ctx.Err() != nil {
					return
				}
				abs := filepath.Join(directory, rels[idx])
				fs, lang, err := treesitter.Extract(abs, directory)
				slots[idx] = slot{fs: fs, lang: lang, err: err}
			}
		}()
	}
	for i := range rels {
		jobs <- i
	}
	close(jobs)
	wg.Wait()

	var out []*callgraph.FileSymbols
	var langs, errs []string
	for i, s := range slots {
		if s.err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", rels[i], s.err))
			if isNotExistErr(s.err) {
				slog.Debug("incremental extract skipped, file missing", "file", rels[i], "err", s.err)
			} else {
				slog.Warn("incremental extract failed", "file", rels[i], "err", s.err)
			}
			continue
		}
		if s.fs == nil {
			continue
		}
		out = append(out, s.fs)
		langs = append(langs, s.lang)
	}
	return out, langs, errs
}

func (p *Pipeline) deleteFileFacts(directory, rel string) error {
	if _, err := p.Index.DeleteSymbolsByFile(directory, rel); err != nil {
		return err
	}
	if err := p.Index.DeleteImportsByFile(directory, rel); err != nil {
		return err
	}
	return p.Index.DeleteCallsByFile(directory, rel)
}

// forget drops both the facts and the bookkeeping for files that are gone.
func (p *Pipeline) forget(directory string, rels []string) error {
	if len(rels) == 0 {
		return nil
	}
	for _, rel := range rels {
		if err := p.deleteFileFacts(directory, rel); err != nil {
			return err
		}
		if p.Legacy != nil {
			if _, err := p.Legacy.DeleteNodesByFile(directory, rel); err != nil {
				return err
			}
		}
	}
	return p.Index.ForgetFiles(directory, rels)
}

// partitionExistingRels splits rels into those that still exist on disk and those
// that are already gone. Missing paths should be forgotten, not extracted.
func partitionExistingRels(directory string, rels []string) (existing, missing []string) {
	for _, rel := range rels {
		abs := filepath.Join(directory, rel)
		if _, err := os.Stat(abs); err != nil {
			if isNotExistErr(err) {
				slog.Debug("incremental sync: file missing, forgetting", "file", rel)
				missing = append(missing, rel)
				continue
			}
			// Permission / transient stat errors: keep trying extract so the real
			// failure surfaces through extractFiles.
			existing = append(existing, rel)
			continue
		}
		existing = append(existing, rel)
	}
	return existing, missing
}

func mergeUniqueRels(base, extra []string) []string {
	if len(extra) == 0 {
		return base
	}
	seen := make(map[string]struct{}, len(base)+len(extra))
	out := make([]string, 0, len(base)+len(extra))
	for _, rel := range base {
		if _, ok := seen[rel]; ok {
			continue
		}
		seen[rel] = struct{}{}
		out = append(out, rel)
	}
	for _, rel := range extra {
		if _, ok := seen[rel]; ok {
			continue
		}
		seen[rel] = struct{}{}
		out = append(out, rel)
	}
	return out
}

func isNotExistErr(err error) bool {
	if err == nil {
		return false
	}
	if os.IsNotExist(err) {
		return true
	}
	// Windows often reports ERROR_PATH_NOT_FOUND for a deleted worktree parent;
	// unwrap and also match common message fragments from wrapped extract errors.
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "cannot find the path") ||
		strings.Contains(msg, "the system cannot find the file") ||
		strings.Contains(msg, "no such file or directory")
}

// sourceRelPaths normalizes paths and keeps only parseable source files.
func (p *Pipeline) sourceRelPaths(directory string, paths []string) []string {
	rels := normalizeRelPaths(directory, paths)
	out := make([]string, 0, len(rels))
	for _, rel := range rels {
		if callgraph.IsSourceFile(filepath.Join(directory, rel)) {
			out = append(out, rel)
		}
	}
	return out
}

// normalizeRelPaths makes paths workspace-relative, slash-separated and unique,
// preserving input order.
func normalizeRelPaths(directory string, paths []string) []string {
	seen := make(map[string]struct{}, len(paths))
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		rel := p
		if filepath.IsAbs(p) {
			r, err := filepath.Rel(directory, p)
			if err != nil {
				continue
			}
			rel = r
		}
		// S-3: Use ToSlash directly; skip Clean for already-normalized paths
		// (most paths from CollectSourceFiles are clean). Only Clean when
		// the path contains "..", "//", or starts with "./" to avoid unnecessary allocation.
		rel = filepath.ToSlash(rel)
		if strings.Contains(rel, "..") || strings.Contains(rel, "//") || strings.HasPrefix(rel, "./") {
			rel = filepath.ToSlash(filepath.Clean(rel))
		}
		if rel == "" || rel == "." || rel == ".." {
			continue
		}
		if _, dup := seen[rel]; dup {
			continue
		}
		seen[rel] = struct{}{}
		out = append(out, rel)
	}
	return out
}

// statFiles records each file's current mtime. Call it before reading the files:
// the stored value has to describe the version about to be extracted.
//
// A file that cannot be stat'ed still gets an entry, with a zero mtime. That is what
// keeps an unreadable file from being reported as new on every check, while any later
// successful stat compares unequal and retries it.
func statFiles(directory string, rels []string) []semindex.IndexedFile {
	out := make([]semindex.IndexedFile, 0, len(rels))
	for _, rel := range rels {
		var mtime int64
		if info, err := os.Stat(filepath.Join(directory, rel)); err == nil {
			mtime = info.ModTime().UnixMilli()
		}
		out = append(out, semindex.IndexedFile{Path: rel, ModTimeMs: mtime})
	}
	return out
}

func sortedKeys(m map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
