package pipeline

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	semindex "github.com/prasenjeet-symon/minicode/internal/semantic/index"
	"github.com/prasenjeet-symon/minicode/internal/semantic/indexer/treesitter"
)

// ProgressFunc receives incremental build updates.
type ProgressFunc func(done, total, symbols, calls int, phase string)

// BuildResult summarizes a pipeline run.
type BuildResult struct {
	FilesProcessed int
	SymbolsWritten int
	ImportsWritten int
	CallsWritten   int
	Errors         []string
}

// Pipeline builds semantic indexes with parallel extract and batched writes.
type Pipeline struct {
	Index        *semindex.Store
	Legacy       *callgraph.Store
	Workers      int
	BatchSize    int
	OnProgress   ProgressFunc
}

// NewPipeline creates a build pipeline with sensible defaults.
func NewPipeline(index *semindex.Store, legacy *callgraph.Store) *Pipeline {
	// Extraction is CPU-bound, so scale with the machine rather than capping.
	w := runtime.NumCPU()
	if w < 1 {
		w = 1
	}
	return &Pipeline{
		Index:     index,
		Legacy:    legacy,
		Workers:   w,
		BatchSize: 100,
	}
}

type extractedItem struct {
	fs   *callgraph.FileSymbols
	lang string
}

// Run performs a full directory scan into symbol/import/call indexes.
func (p *Pipeline) Run(ctx context.Context, directory string, rebuild bool) (*BuildResult, error) {
	if p.Index == nil {
		return nil, fmt.Errorf("semantic index store is nil")
	}
	if rebuild {
		if err := p.Index.DeleteByDirectory(directory); err != nil {
			return nil, err
		}
		if err := p.Index.DeleteRelationsByDirectory(directory); err != nil {
			return nil, err
		}
		if p.Legacy != nil {
			_ = p.Legacy.DeleteNodesByDirectory(directory)
		}
	}

	files, err := callgraph.CollectSourceFiles(directory)
	if err != nil {
		return nil, err
	}
	total := len(files)
	result := &BuildResult{}
	if total == 0 {
		return result, nil
	}

	// Buffer must hold all extract results while the consumer flushes large batches;
	// a small buffer deadlocks when total > cap and workers block on send.
	results := make(chan extractedItem, total)

	p.report(0, total, 0, 0, "extract")

	type job struct{ path string }
	jobs := make(chan job, p.Workers*2)
	var wg sync.WaitGroup
	var errMu sync.Mutex
	var doneFiles atomic.Int32

	for i := 0; i < p.Workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				if ctx.Err() != nil {
					return
				}
				fs, lang, err := treesitter.Extract(j.path, directory)
				if err != nil {
					rel, _ := filepath.Rel(directory, j.path)
					errMu.Lock()
					result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", rel, err))
					errMu.Unlock()
					slog.Warn("semantic extract failed", "file", rel, "err", err)
				} else if fs != nil {
					results <- extractedItem{fs: fs, lang: lang}
				}
				n := int(doneFiles.Add(1))
				if n%20 == 0 || n == total {
					p.report(n, total, result.SymbolsWritten, result.CallsWritten, "extract")
				}
			}
		}()
	}

	go func() {
		for _, f := range files {
			select {
			case <-ctx.Done():
				close(jobs)
				return
			case jobs <- job{path: f}:
			}
		}
		close(jobs)
		wg.Wait()
		close(results)
	}()

	var batch []*callgraph.FileSymbols
	var batchLang []string
	flushSymbols := func() error {
		if len(batch) == 0 {
			return nil
		}
		var allSyms []semindex.SymbolRecord
		var allImports []semindex.ImportRecord
		for i, fs := range batch {
			lang := ""
			if i < len(batchLang) {
				lang = batchLang[i]
			}
			syms, imps := treesitter.FileToRecords(directory, lang, fs)
			allSyms = append(allSyms, syms...)
			allImports = append(allImports, imps...)
		}
		if _, err := p.Index.UpsertSymbolsBatch(allSyms); err != nil {
			return err
		}
		if err := p.Index.UpsertImportsBatch(allImports); err != nil {
			return err
		}
		result.SymbolsWritten += len(allSyms)
		result.ImportsWritten += len(allImports)
		if p.Legacy != nil {
			b := callgraph.NewBuilder(p.Legacy, directory)
			if _, err := b.IngestFiles(batch); err != nil {
				return err
			}
		}
		batch = batch[:0]
		batchLang = batchLang[:0]
		p.report(int(doneFiles.Load()), total, result.SymbolsWritten, result.CallsWritten, "symbols")
		return nil
	}

	var allExtracted []*callgraph.FileSymbols
	for item := range results {
		batch = append(batch, item.fs)
		batchLang = append(batchLang, item.lang)
		allExtracted = append(allExtracted, item.fs)
		if len(batch) >= p.BatchSize {
			if err := flushSymbols(); err != nil {
				return result, err
			}
		}
	}
	if err := flushSymbols(); err != nil {
		return result, err
	}
	result.FilesProcessed = len(allExtracted)

	p.report(total, total, result.SymbolsWritten, 0, "edges")
	symMap, err := p.Index.LoadSymbolMap(directory)
	if err != nil {
		return result, err
	}

	var callBatch []semindex.CallRecord
	flushCalls := func() error {
		if len(callBatch) == 0 {
			return nil
		}
		if err := p.Index.UpsertCallsBatch(callBatch); err != nil {
			return err
		}
		result.CallsWritten += len(callBatch)
		callBatch = callBatch[:0]
		p.report(total, total, result.SymbolsWritten, result.CallsWritten, "edges")
		return nil
	}

	// Built once: the resolver's lookup tables are O(total symbols), so building
	// them per file made this phase O(files x symbols).
	resolver := treesitter.NewSymbolResolver(symMap)
	// Lets an import path resolve to the package the index actually stores.
	if pkgDirs, err := p.Index.LoadPackageDirs(directory); err == nil {
		resolver.SetPackageDirs(pkgDirs)
	}
	if pkgImports, err := p.Index.LoadPackageImports(directory); err == nil {
		resolver.SetPackageImports(pkgImports)
	}
	if memberTypes, err := p.Index.LoadMemberTypes(directory); err == nil {
		resolver.SetMemberTypes(memberTypes)
	}
	for _, fs := range allExtracted {
		calls := resolver.Resolve(directory, fs)
		callBatch = append(callBatch, calls...)
		if len(callBatch) >= 500 {
			if err := flushCalls(); err != nil {
				return result, err
			}
		}
	}
	if err := flushCalls(); err != nil {
		return result, err
	}

	// A type-checked backend replaces the baseline for the files it covers. This runs
	// before reachability annotation so flags and relations are computed on the final
	// data rather than on facts that are about to be replaced.
	p.report(total, total, result.SymbolsWritten, result.CallsWritten, "types")
	if err := p.applyBackends(ctx, directory); err != nil {
		return result, err
	}

	// Reachability annotation runs last: it needs both symbol ids and call edges.
	p.report(total, total, result.SymbolsWritten, result.CallsWritten, "relations")
	if err := p.annotateReachability(directory, allExtracted); err != nil {
		return result, err
	}

	p.report(total, total, result.SymbolsWritten, result.CallsWritten, "done")
	return result, nil
}

func (p *Pipeline) report(done, total, symbols, calls int, phase string) {
	if p.OnProgress != nil {
		p.OnProgress(done, total, symbols, calls, phase)
	}
}

// SyncFile re-indexes one source file into symbol/import/call indexes and legacy callgraph.
func (p *Pipeline) SyncFile(ctx context.Context, directory, filePath string) error {
	if p.Index == nil {
		if p.Legacy != nil {
			return callgraph.SyncFileIfSource(p.Legacy, directory, filePath)
		}
		return nil
	}
	absPath := filePath
	if !filepath.IsAbs(absPath) {
		absPath = filepath.Join(directory, filePath)
	}
	if !callgraph.IsSourceFile(absPath) {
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
	rel = filepath.ToSlash(rel)

	if ctx.Err() != nil {
		return ctx.Err()
	}
	if _, err := p.Index.DeleteSymbolsByFile(directory, rel); err != nil {
		return err
	}
	if err := p.Index.DeleteImportsByFile(directory, rel); err != nil {
		return err
	}
	if err := p.Index.DeleteCallsByFile(directory, rel); err != nil {
		return err
	}

	fs, lang, err := treesitter.Extract(absPath, directory)
	if err != nil {
		if p.Legacy != nil {
			return callgraph.SyncFileIfSource(p.Legacy, directory, rel)
		}
		return err
	}
	if fs != nil {
		syms, imps := treesitter.FileToRecords(directory, lang, fs)
		if _, err := p.Index.UpsertSymbolsBatch(syms); err != nil {
			return err
		}
		if err := p.Index.UpsertImportsBatch(imps); err != nil {
			return err
		}
		// Load only what this file can resolve against; the full workspace map
		// would be a whole-table scan on every save.
		packages, names := treesitter.ResolutionScope(fs)
		symMap, err := p.Index.LoadSymbolMapForRefs(directory, packages, names)
		if err != nil {
			return err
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
		calls := resolver.Resolve(directory, fs)
		if err := p.Index.UpsertCallsBatch(calls); err != nil {
			return err
		}
	}

	if p.Legacy != nil {
		return callgraph.SyncFileIfSource(p.Legacy, directory, rel)
	}
	return nil
}
