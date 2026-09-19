package pipeline

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sort"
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
//
// Worker count is capped at min(NumCPU/2, 4) to avoid saturating the machine
// during tree-sitter GLR parsing (CPU-intensive, non-preemptible). The old
// NumCPU/2 cap caused 8+ concurrent parses on 16-core machines, maxing out
// the CPU. Override via the Pipeline.Workers field after construction.
func NewPipeline(index *semindex.Store, legacy *callgraph.Store) *Pipeline {
	w := runtime.NumCPU() / 2
	if w < 1 {
		w = 1
	}
	if w > 4 {
		w = 4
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
		if err := p.Index.PurgeDirectory(directory); err != nil {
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

	// Stamped before any file is read, so the recorded mtime describes the content
	// this build actually extracted. Taken afterwards, a write arriving during the
	// build would look older than the index and never be picked up.
	stamps := statFiles(directory, normalizeRelPaths(directory, files))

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
		if err := p.Index.UpsertSymbolsBatch(allSyms); err != nil {
			return err
		}
		if err := p.Index.UpsertImportsBatch(allImports); err != nil {
			return err
		}
		result.SymbolsWritten += len(allSyms)
		result.ImportsWritten += len(allImports)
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

	// Workers finish in whatever order the filesystem and scheduler produce, so put
	// the files back in a fixed order before anything resolves references against
	// them. Two builds of an unchanged tree should agree.
	sort.Slice(allExtracted, func(i, j int) bool { return allExtracted[i].RelPath < allExtracted[j].RelPath })

	// The legacy graph is ingested once, over every file, rather than per batch.
	// Per batch it could only resolve references whose target happened to land in
	// the same hundred files, and it paid a transaction for each — the full-scan
	// builder always did it in one pass.
	if p.Legacy != nil {
		b := callgraph.NewBuilder(p.Legacy, directory)
		if _, err := b.IngestFiles(allExtracted); err != nil {
			return result, err
		}
	}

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
	//
	// The edge-resolution symMap is forwarded so the first successful backend can
	// skip a redundant reload.
	p.report(total, total, result.SymbolsWritten, result.CallsWritten, "types")
	backendSymMap, err := p.applyBackends(ctx, directory, symMap)
	if err != nil {
		return result, err
	}

	// Reachability annotation runs last: it needs both symbol ids and call edges.
	// It reuses the map the backend phase already loaded when there is one; only a
	// build where no backend applied has to read the symbol table again.
	p.report(total, total, result.SymbolsWritten, result.CallsWritten, "relations")
	if err := p.annotateReachability(directory, allExtracted, backendSymMap); err != nil {
		return result, err
	}
	// Release the full extraction results: every symbol is now written to disk
	// and the only remaining use would be GC visiting dead pointers.
	allExtracted = nil

	// Record every file the scan visited, not only the ones that yielded symbols. A
	// file skipped as oversized or rejected by the parser was still decided about;
	// leaving it unrecorded would make every later staleness check report it as new.
	if err := p.Index.MarkFilesIndexed(directory, stamps); err != nil {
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

// SyncFile re-indexes one source file into symbol/import/call indexes and legacy
// callgraph. A file that no longer exists on disk has its facts removed instead.
func (p *Pipeline) SyncFile(ctx context.Context, directory, filePath string) error {
	abs := filePath
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(directory, filePath)
	}
	if _, err := os.Stat(abs); os.IsNotExist(err) {
		_, err := p.ForgetFiles(ctx, directory, []string{filePath})
		return err
	}
	_, err := p.SyncFiles(ctx, directory, []string{filePath})
	return err
}
