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
// Two-pass architecture (down from four):
//
//   Pass 1 (extract + symbols + legacy + interfaces):
//     Parse once, then in the same batch: write symbols/imports, feed legacy
//     callgraph ingest, and collect InterfaceDefs.  No file is parsed twice
//     for these three consumers.
//
//   Pass 2 (extract + reference resolution):
//     Parse again, build call edges using the resolver.  This pass must follow
//     Pass 1 because the resolver needs every symbol written before it can
//     resolve cross-file calls.
//
// CPU cost drops from 4× to 2× file parses, with no increase in peak memory
// because batches are flushed and released between passes.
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

	// ── Pass 1: Extract + symbols/imports + legacy ingest + InterfaceDefs ──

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

	// Stream batches: flush symbols + imports, legacy ingest, collect
	// InterfaceDefs — all from the same parse.
	var batch []*callgraph.FileSymbols
	var batchLang []string
	var relPaths []string
	var allInterfaces []callgraph.InterfaceDef // tiny, kept for Pass 2

	legacyBuilder := callgraph.NewBuilder(p.Legacy, directory)

	flushBatch := func() error {
		if len(batch) == 0 {
			return nil
		}

		// 1a. Write symbols + imports.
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

		// 1b. Legacy callgraph ingest (same parse, no re-extraction).
		if p.Legacy != nil {
			if _, err := legacyBuilder.IngestFiles(batch); err != nil {
				slog.Warn("legacy ingest failed", "err", err)
			}
		}

		// 1c. Collect InterfaceDefs (tiny structs, negligible memory).
		for _, fs := range batch {
			allInterfaces = append(allInterfaces, fs.Interfaces...)
		}

		batch = batch[:0]
		batchLang = batchLang[:0]
		p.report(int(doneFiles.Load()), total, result.SymbolsWritten, result.CallsWritten, "symbols")
		return nil
	}

	for item := range results {
		batch = append(batch, item.fs)
		batchLang = append(batchLang, item.lang)
		relPaths = append(relPaths, item.fs.RelPath)
		if len(batch) >= p.BatchSize {
			if err := flushBatch(); err != nil {
				return result, err
			}
		}
	}
	if err := flushBatch(); err != nil {
		return result, err
	}
	result.FilesProcessed = len(relPaths)
	sort.Strings(relPaths)

	// ── Pass 2: Extract + reference resolution ──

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

	if err := p.resolveReferencesBatched(ctx, directory, relPaths, resolver, &callBatch, flushCalls, total, result); err != nil {
		return result, err
	}
	if err := flushCalls(); err != nil {
		return result, err
	}

	// ── Backends (pass existing symMap to avoid redundant reloads) ──

	p.report(total, total, result.SymbolsWritten, result.CallsWritten, "types")
	backendSymMap, err := p.applyBackends(ctx, directory, symMap)
	if err != nil {
		return result, err
	}

	// ── Reachability annotation using interfaces collected in Pass 1 ──

	p.report(total, total, result.SymbolsWritten, result.CallsWritten, "relations")
	if err := p.annotateReachabilityFromInterfaces(ctx, directory, allInterfaces, backendSymMap); err != nil {
		return result, err
	}

	// Shrink parser/tagger pools that grew to peak during extraction, then
	// hint the GC to reclaim the freed arenas.
	callgraph.ClearPools()
	runtime.GC()

	if err := p.Index.MarkFilesIndexed(directory, stamps); err != nil {
		return result, err
	}

	p.report(total, total, result.SymbolsWritten, result.CallsWritten, "done")
	return result, nil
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

// annotateReachabilityFromInterfaces matches interface requirements against type
// method sets to discover implementation relationships.  The InterfaceDefs were
// collected during Pass 1, so no file re-extraction is needed here.
func (p *Pipeline) annotateReachabilityFromInterfaces(ctx context.Context, directory string, interfaces []callgraph.InterfaceDef, symMap map[semindex.SymbolKey]int64) error {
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

	// Match interfaces against types using the InterfaceDefs collected in Pass 1.
	// No file re-extraction needed — the data was gathered during the first parse.
	var relations []semindex.SymbolRelation
	var interfaceMethodIDs []int64

	for _, iface := range interfaces {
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
