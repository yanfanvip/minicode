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
// Worker count is capped at min(2, NumCPU/4) to avoid saturating the machine
// during tree-sitter GLR parsing (CPU-intensive, non-preemptible). On 16-core
// machines this yields 2 workers instead of the previous 8, preventing 1600%
// CPU usage while still keeping the parse pipeline busy. Override via the
// Pipeline.Workers field after construction.
func NewPipeline(index *semindex.Store, legacy *callgraph.Store) *Pipeline {
	w := runtime.NumCPU() / 4
	if w < 1 {
		w = 1
	}
	if w > 2 {
		w = 2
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
//
// Memory optimization: extracted files are processed in streaming fashion —
// symbols are flushed to SQLite in batches and the extracted data is released
// as early as possible. Instead of holding allFileSymbols in memory for the
// entire build, we sort only the relative paths needed for legacy ingest and
// resolve references in a second pass with a fresh extract.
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
	// this build actually extracted.
	stamps := statFiles(directory, normalizeRelPaths(directory, files))

	// Phase 1: Extract + write symbols/import in streaming batches.
	// Buffer is bounded to Workers*4 to apply backpressure and limit memory.
	results := make(chan extractedItem, min(p.Workers*4, total))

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

	// Streaming symbol write: flush each batch and release extracted data.
	// collectRelPaths accumulates only the relative paths needed for the legacy
	// ingest and reference-resolution passes (not the full FileSymbols objects).
	var batch []*callgraph.FileSymbols
	var batchLang []string
	var relPaths []string // sorted relative paths for later passes
	batchCount := 0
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
		// Release the extracted data from this batch to free memory.
		batch = batch[:0]
		batchLang = batchLang[:0]
		batchCount++
		p.report(int(doneFiles.Load()), total, result.SymbolsWritten, result.CallsWritten, "symbols")
		return nil
	}

	for item := range results {
		batch = append(batch, item.fs)
		batchLang = append(batchLang, item.lang)
		relPaths = append(relPaths, item.fs.RelPath)
		if len(batch) >= p.BatchSize {
			if err := flushSymbols(); err != nil {
				return result, err
			}
		}
	}
	if err := flushSymbols(); err != nil {
		return result, err
	}
	result.FilesProcessed = len(relPaths)

	// Release the results channel memory.
	sort.Strings(relPaths)

	// Phase 2: Legacy graph ingest — re-extract files in batches to avoid
	// holding allFileSymbols in memory. Only the legacy store needs the full
	// FileSymbols, so we re-parse in small batches.
	if p.Legacy != nil {
		if err := p.ingestLegacyBatched(ctx, directory, relPaths); err != nil {
			return result, err
		}
	}

	// Phase 3: Reference resolution — load symbol map once, build resolver once,
	// then resolve in streaming fashion.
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
	if pkgDirs, err := p.Index.LoadPackageDirs(directory); err == nil {
		resolver.SetPackageDirs(pkgDirs)
	}
	if pkgImports, err := p.Index.LoadPackageImports(directory); err == nil {
		resolver.SetPackageImports(pkgImports)
	}
	if memberTypes, err := p.Index.LoadMemberTypes(directory); err == nil {
		resolver.SetMemberTypes(memberTypes)
	}

	// Re-extract files in streaming batches for reference resolution.
	// This avoids holding allExtracted in memory while still reusing the
	// single resolver instance (PIPE-6).
	if err := p.resolveReferencesBatched(ctx, directory, relPaths, resolver, &callBatch, flushCalls, total, result); err != nil {
		return result, err
	}
	if err := flushCalls(); err != nil {
		return result, err
	}

	// Phase 4: Backends — pass existing symMap to avoid redundant reloads (PIPE-5).
	p.report(total, total, result.SymbolsWritten, result.CallsWritten, "types")
	backendSymMap, err := p.applyBackends(ctx, directory, symMap)
	if err != nil {
		return result, err
	}

	// Phase 5: Reachability annotation — re-extract files in small batches to
	// collect only InterfaceDefs (tiny per-file), avoiding holding allExtracted
	// in memory while still using the original annotation logic.
	p.report(total, total, result.SymbolsWritten, result.CallsWritten, "relations")
	if err := p.annotateReachabilityBatched(ctx, directory, relPaths, backendSymMap); err != nil {
		return result, err
	}

	// Shrink parser/tagger pools that grew to peak during extraction, then
	// hint the GC to reclaim the freed arenas.
	callgraph.ClearPools()
	runtime.GC()

	// Record every file the scan visited.
	if err := p.Index.MarkFilesIndexed(directory, stamps); err != nil {
		return result, err
	}

	p.report(total, total, result.SymbolsWritten, result.CallsWritten, "done")
	return result, nil
}

// ingestLegacyBatched re-extracts files in small batches for the legacy
// callgraph store, releasing each batch's FileSymbols after ingestion.
func (p *Pipeline) ingestLegacyBatched(ctx context.Context, directory string, relPaths []string) error {
	b := callgraph.NewBuilder(p.Legacy, directory)
	const legacyBatchSize = 50
	for i := 0; i < len(relPaths); i += legacyBatchSize {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		end := i + legacyBatchSize
		if end > len(relPaths) {
			end = len(relPaths)
		}
		batch := relPaths[i:end]
		var extracted []*callgraph.FileSymbols
		for _, rel := range batch {
			abs := filepath.Join(directory, rel)
			fs, _, err := treesitter.Extract(abs, directory)
			if err != nil {
				continue
			}
			if fs != nil {
				extracted = append(extracted, fs)
			}
		}
		if _, err := b.IngestFiles(extracted); err != nil {
			return err
		}
		// Release batch memory.
		extracted = nil
	}
	return nil
}

// resolveReferencesBatched re-extracts files in streaming batches for reference
// resolution, reusing a single SymbolResolver instance (PIPE-6).
func (p *Pipeline) resolveReferencesBatched(ctx context.Context, directory string, relPaths []string, resolver *treesitter.SymbolResolver, callBatch *[]semindex.CallRecord, flushCalls func() error, total int, result *BuildResult) error {
	const resolveBatchSize = 50
	for i := 0; i < len(relPaths); i += resolveBatchSize {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		end := i + resolveBatchSize
		if end > len(relPaths) {
			end = len(relPaths)
		}
		batch := relPaths[i:end]
		for _, rel := range batch {
			abs := filepath.Join(directory, rel)
			fs, _, err := treesitter.Extract(abs, directory)
			if err != nil || fs == nil {
				continue
			}
			calls := resolver.Resolve(directory, fs)
			*callBatch = append(*callBatch, calls...)
			if len(*callBatch) >= 500 {
				if err := flushCalls(); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (p *Pipeline) report(done, total, symbols, calls int, phase string) {
	if p.OnProgress != nil {
		p.OnProgress(done, total, symbols, calls, phase)
	}
}

// annotateReachabilityBatched re-extracts files in small batches to collect
// InterfaceDefs, then delegates to the original annotateReachability logic.
// This avoids holding all extracted files in memory at once while preserving
// the correctness of the original annotation (which reads InterfaceDefs from
// FileSymbols, not from the symbol_index).
func (p *Pipeline) annotateReachabilityBatched(ctx context.Context, directory string, relPaths []string, symMap map[semindex.SymbolKey]int64) error {
	if symMap == nil {
		loaded, err := p.Index.LoadSymbolMap(directory)
		if err != nil {
			return err
		}
		symMap = loaded
	}
	if len(symMap) == 0 {
		return nil
	}

	// methodsByType[pkg][Type] = set of method names declared on that type.
	methodsByType := map[string]map[string]map[string]struct{}{}
	idFor := func(pkg, name string) int64 { return symMap[semindex.SymbolKey{Package: pkg, Name: name}] }

	for key := range symMap {
		recv := callgraph.ReceiverName(key.Name)
		if recv == "" {
			continue
		}
		if methodsByType[key.Package] == nil {
			methodsByType[key.Package] = map[string]map[string]struct{}{}
		}
		if methodsByType[key.Package][recv] == nil {
			methodsByType[key.Package][recv] = map[string]struct{}{}
		}
		methodsByType[key.Package][recv][callgraph.MethodName(key.Name)] = struct{}{}
	}

	// Re-extract files in batches, collecting only InterfaceDefs.
	// The InterfaceDef struct is tiny (package + name + method names),
	// so even hundreds of files add negligible memory.
	var relations []semindex.SymbolRelation
	var interfaceMethodIDs []int64

	const reachBatchSize = 50
	for i := 0; i < len(relPaths); i += reachBatchSize {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		end := i + reachBatchSize
		if end > len(relPaths) {
			end = len(relPaths)
		}
		batch := relPaths[i:end]
		for _, rel := range batch {
			abs := filepath.Join(directory, rel)
			fs, _, err := treesitter.Extract(abs, directory)
			if err != nil || fs == nil {
				continue
			}
			for _, iface := range fs.Interfaces {
				if len(iface.Methods) == 0 {
					continue
				}
				ifaceID := idFor(iface.Package, iface.Name)
				for typeName, have := range methodsByType[iface.Package] {
					if typeName == iface.Name {
						continue
					}
					if !hasAllMethods(have, iface.Methods) {
						continue
					}
					if typeID := idFor(iface.Package, typeName); typeID != 0 && ifaceID != 0 {
						relations = append(relations, semindex.SymbolRelation{
							Directory: directory, FromID: typeID, ToID: ifaceID,
							Kind: semindex.RelationImplementation,
						})
					}
					for _, m := range iface.Methods {
						if id := idFor(iface.Package, typeName+"."+m); id != 0 {
							interfaceMethodIDs = append(interfaceMethodIDs, id)
						}
					}
				}
			}
		}
	}

	if err := p.Index.UpsertRelationsBatch(relations); err != nil {
		return err
	}
	if err := p.Index.AddSymbolFlags(interfaceMethodIDs, semindex.FlagInterfaceMethod); err != nil {
		return err
	}

	addressTaken, err := p.Index.AddressTakenSymbolIDs(directory)
	if err != nil {
		return err
	}
	return p.Index.AddSymbolFlags(addressTaken, semindex.FlagAddressTaken)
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
