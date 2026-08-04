package callgraph

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func readFileBytes(path string) ([]byte, error) {
	return os.ReadFile(path)
}

// BuildResult summarizes a call graph build run.
type BuildResult struct {
	FilesProcessed int
	NodesUpserted  int
	EdgesAdded     int
	Errors         []string
}

// Builder scans a project directory and populates the call graph store using
// tree-sitter static analysis (github.com/odvcencio/gotreesitter).
type Builder struct {
	Store     *Store
	Directory string
}

// NewBuilder creates a Builder for the given project directory.
func NewBuilder(store *Store, directory string) *Builder {
	return &Builder{Store: store, Directory: directory}
}

// Run performs a full scan of Directory and writes nodes and edges to the store.
func (b *Builder) Run(ctx context.Context) (*BuildResult, error) {
	if b.Store == nil {
		return nil, fmt.Errorf("call graph store is nil")
	}

	files, err := CollectSourceFiles(b.Directory)
	if err != nil {
		return nil, fmt.Errorf("collect source files: %w", err)
	}

	result := &BuildResult{}
	var extracted []*FileSymbols

	for _, absPath := range files {
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		fs, err := ExtractFile(absPath, b.Directory)
		if err != nil {
			rel, _ := filepath.Rel(b.Directory, absPath)
			msg := fmt.Sprintf("%s: %v", rel, err)
			result.Errors = append(result.Errors, msg)
			slog.Warn("callgraph extract failed", "file", rel, "err", err)
			continue
		}
		if fs == nil {
			continue
		}
		extracted = append(extracted, fs)
	}

	ingestResult, err := b.ingestFiles(extracted)
	if err != nil {
		return result, err
	}
	result.FilesProcessed = len(extracted)
	result.NodesUpserted = ingestResult.NodesUpserted
	result.EdgesAdded = ingestResult.EdgesAdded
	return result, nil
}

// SyncFile re-parses a single file and updates the store (delete-then-reinsert).
func SyncFile(store *Store, directory, relFilePath string) error {
	absPath := relFilePath
	if !filepath.IsAbs(absPath) {
		absPath = filepath.Join(directory, relFilePath)
	}
	relPath := relFilePath
	if filepath.IsAbs(relFilePath) {
		var err error
		relPath, err = filepath.Rel(directory, absPath)
		if err != nil {
			relPath = relFilePath
		}
	}
	relPath = filepath.ToSlash(relPath)

	// Snapshot existing node IDs for this file so we can clean up removed symbols
	// after re-parsing while preserving IDs for symbols that still exist (keeping
	// cross-file edges intact).
	oldIDs, err := store.ListNodeIDsByFile(directory, relPath)
	if err != nil {
		// Fallback: if we cannot read old IDs, fall back to full delete.
		if _, dErr := store.DeleteNodesByFile(directory, relPath); dErr != nil {
			return dErr
		}
		oldIDs = nil
	}

	fs, err := ExtractFile(absPath, directory)
	if err != nil {
		if os.IsNotExist(err) {
			// File was deleted — clean up all its nodes.
			if oldIDs != nil {
				for id := range oldIDs {
					_ = store.DeleteNode(id)
				}
			} else {
				_, _ = store.DeleteNodesByFile(directory, relPath)
			}
			return nil
		}
		return err
	}
	if fs == nil {
		return nil
	}

	b := &Builder{Store: store, Directory: directory}
	if _, err := b.ingestFiles([]*FileSymbols{fs}); err != nil {
		return err
	}

	// Remove symbols that were previously in this file but no longer exist in
	// the re-parsed output. Their cross-file edges are cascade-deleted.
	if oldIDs != nil {
		// Collect the IDs that survived (still exist after upsert).
		newIDs, err := store.ListNodeIDsByFile(directory, relPath)
		if err == nil {
			for id := range oldIDs {
				if _, still := newIDs[id]; !still {
					_ = store.DeleteNode(id)
				}
			}
		}
	}

	return nil
}

func (b *Builder) IngestFiles(extracted []*FileSymbols) (*BuildResult, error) {
	return b.ingestFiles(extracted)
}

func (b *Builder) ingestFiles(extracted []*FileSymbols) (*BuildResult, error) {
	result := &BuildResult{FilesProcessed: len(extracted)}

	nodeIDByKey := make(map[nodeKey]int64)
	pkgSymbols := make(map[string]map[string]int64)

	for _, fs := range extracted {
		for _, d := range fs.Defs {
			// Function locals are declarations, not workspace symbols. Without this
			// the legacy graph fills up with local variables, and same-named locals
			// in different functions collide on (package, symbol).
			if d.Local {
				continue
			}
			node, err := b.Store.UpsertNode(CallNode{
				Directory: b.Directory,
				Package:   d.Package,
				Symbol:    d.Symbol,
				FilePath:  fs.RelPath,
				Line:      d.Line,
				Kind:      d.Kind,
				Signature: d.Signature,
			})
			if err != nil {
				return result, err
			}
			result.NodesUpserted++
			key := nodeKey{d.Package, d.Symbol}
			nodeIDByKey[key] = node.ID
			if pkgSymbols[d.Package] == nil {
				pkgSymbols[d.Package] = make(map[string]int64)
			}
			pkgSymbols[d.Package][d.Symbol] = node.ID
		}
	}

	var edges []CallEdge
	edgeSeen := make(map[string]struct{})

	for _, fs := range extracted {
		callerByByte := buildCallerIndex(fs.Defs)
		for _, ref := range fs.Refs {
			if ref.RefKind == "reference.import" {
				calleeID := resolveSymbol(ref.Name, ref.Package, nodeIDByKey, pkgSymbols)
				if calleeID == 0 {
					modNode, err := b.Store.UpsertNode(CallNode{
						Directory: b.Directory,
						Package:   ref.Name,
						Symbol:    ref.Name,
						FilePath:  fs.RelPath,
						Line:      ref.Line,
						Kind:      KindModule,
					})
					if err != nil {
						continue
					}
					calleeID = modNode.ID
				}
				callerID := findCallerID(ref, callerByByte, ref.Package, nodeIDByKey)
				if callerID == 0 {
					continue
				}
				addEdge(&edges, edgeSeen, b.Directory, callerID, calleeID, CallImports)
				continue
			}
			if !strings.HasPrefix(ref.RefKind, "reference.") {
				continue
			}
			callerID := findCallerID(ref, callerByByte, ref.Package, nodeIDByKey)
			if callerID == 0 {
				continue
			}
			calleeID := resolveCallTarget(ref.Name, ref.Package, nodeIDByKey, pkgSymbols)
			if calleeID == 0 || callerID == calleeID {
				continue
			}
			addEdge(&edges, edgeSeen, b.Directory, callerID, calleeID, callTypeFromReference(ref.RefKind))
		}
	}

	if len(edges) > 0 {
		if err := b.Store.AddEdgesBatch(edges); err != nil {
			return result, err
		}
		result.EdgesAdded = len(edges)
	}
	return result, nil
}

func buildCallerIndex(defs []SymbolDef) []SymbolDef {
	out := append([]SymbolDef(nil), defs...)
	sort.Slice(out, func(i, j int) bool {
		return out[i].StartByte < out[j].StartByte
	})
	return out
}

func findCallerID(ref SymbolRef, defs []SymbolDef, pkg string, nodeIDByKey map[nodeKey]int64) int64 {
	var best *SymbolDef
	for i := range defs {
		d := &defs[i]
		if ref.StartByte < d.StartByte || ref.StartByte >= d.EndByte {
			continue
		}
		if best == nil || d.StartByte > best.StartByte {
			best = d
		}
	}
	if best == nil {
		return 0
	}
	return nodeIDByKey[nodeKey{best.Package, best.Symbol}]
}

type nodeKey struct {
	pkg    string
	symbol string
}

func resolveCallTarget(name, pkg string, nodeIDByKey map[nodeKey]int64, pkgSymbols map[string]map[string]int64) int64 {
	if id := resolveSymbol(name, pkg, nodeIDByKey, pkgSymbols); id != 0 {
		return id
	}
	// selector call: Type.Method — try method suffix match in same package
	if i := strings.LastIndex(name, "."); i >= 0 {
		method := name[i+1:]
		if id := resolveSymbol(method, pkg, nodeIDByKey, pkgSymbols); id != 0 {
			return id
		}
		for sym, id := range pkgSymbols[pkg] {
			if strings.HasSuffix(sym, "."+method) || sym == method {
				return id
			}
		}
	}
	return 0
}

func resolveSymbol(name, pkg string, nodeIDByKey map[nodeKey]int64, pkgSymbols map[string]map[string]int64) int64 {
	if id, ok := nodeIDByKey[nodeKey{pkg, name}]; ok {
		return id
	}
	if syms, ok := pkgSymbols[pkg]; ok {
		if id, ok := syms[name]; ok {
			return id
		}
	}
	// Global fallback: first match by symbol name
	for key, id := range nodeIDByKey {
		if key.symbol == name {
			return id
		}
	}
	return 0
}

func addEdge(edges *[]CallEdge, seen map[string]struct{}, directory string, callerID, calleeID int64, ct CallType) {
	key := fmt.Sprintf("%d:%d:%s", callerID, calleeID, ct)
	if _, ok := seen[key]; ok {
		return
	}
	seen[key] = struct{}{}
	*edges = append(*edges, CallEdge{
		Directory: directory,
		CallerID:  callerID,
		CalleeID:  calleeID,
		CallType:  ct,
	})
}
