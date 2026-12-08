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
// Files are processed in batches of 50 to avoid holding the entire extracted set
// in memory, consistent with the pipeline's ingestLegacyBatched strategy.
func (b *Builder) Run(ctx context.Context) (*BuildResult, error) {
	if b.Store == nil {
		return nil, fmt.Errorf("call graph store is nil")
	}

	files, err := CollectSourceFiles(b.Directory)
	if err != nil {
		return nil, fmt.Errorf("collect source files: %w", err)
	}

	result := &BuildResult{}
	const batchSize = 50

	for i := 0; i < len(files); i += batchSize {
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		end := i + batchSize
		if end > len(files) {
			end = len(files)
		}
		batch := files[i:end]
		var extracted []*FileSymbols
		for _, absPath := range batch {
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
		result.FilesProcessed += len(extracted)
		result.NodesUpserted += ingestResult.NodesUpserted
		result.EdgesAdded += ingestResult.EdgesAdded
		// Release batch memory.
		extracted = nil
	}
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

	idx := newSymbolIndex()

	// ── Definitions. Collected first so the whole set lands in one transaction:
	// upserting them one at a time meant a commit — and under WAL a log write —
	// per symbol. The slices are pre-sized to the total definition count (an upper
	// bound once locals are filtered out) so appending one symbol at a time does
	// not repeatedly grow+copy the backing arrays.
	defCount := 0
	for _, fs := range extracted {
		defCount += len(fs.Defs)
	}
	defNodes := make([]CallNode, 0, defCount)
	defKeys := make([]nodeKey, 0, defCount)
	for _, fs := range extracted {
		for _, d := range fs.Defs {
			// Function locals are declarations, not workspace symbols. Without this
			// the legacy graph fills up with local variables, and same-named locals
			// in different functions collide on (package, symbol).
			if d.Local {
				continue
			}
			defNodes = append(defNodes, CallNode{
				Directory: b.Directory,
				Package:   d.Package,
				Symbol:    d.Symbol,
				FilePath:  fs.RelPath,
				Line:      d.Line,
				EndLine:   d.EndLine,
				Kind:      d.Kind,
				Signature: d.Signature,
			})
			defKeys = append(defKeys, nodeKey{d.Package, d.Symbol})
		}
	}
	defIDs, err := b.Store.UpsertNodesBatch(defNodes)
	if err != nil {
		return result, err
	}
	for i, key := range defKeys {
		idx.add(key, defIDs[i])
	}
	result.NodesUpserted = len(defIDs)

	// ── Module nodes for imports that name nothing in the workspace. Gathered in
	// one pass so they too are a single transaction, and so they are registered
	// after every real definition: an import must never shadow a symbol of the
	// same name.
	if err := b.ingestModuleNodes(extracted, idx); err != nil {
		return result, err
	}

	// ── Edges. Pre-sized to the reference count (an upper bound on resolved
	// edges) so the slice and de-dup map do not grow repeatedly as calls resolve.
	refCount := 0
	for _, fs := range extracted {
		refCount += len(fs.Refs)
	}
	edges := make([]CallEdge, 0, refCount)
	edgeSeen := make(map[edgeKey]struct{}, refCount)

	// callerBuf is reused across files to sort each file's definitions without a
	// fresh allocation per file.
	var callerBuf []SymbolDef
	for _, fs := range extracted {
		callerBuf = buildCallerIndex(fs.Defs, callerBuf[:0])
		callerByByte := callerBuf
		for _, ref := range fs.Refs {
			isImport := ref.RefKind == "reference.import"
			if !isImport && !strings.HasPrefix(ref.RefKind, "reference.") {
				continue
			}
			callerID := findCallerID(ref, callerByByte, idx)
			if callerID == 0 {
				continue
			}
			var calleeID int64
			ct := CallImports
			if isImport {
				calleeID = idx.resolve(ref.Name, ref.Package)
			} else {
				calleeID = idx.resolveCallTarget(ref.Name, ref.Package)
				ct = callTypeFromReference(ref.RefKind)
			}
			if calleeID == 0 || callerID == calleeID {
				continue
			}
			addEdge(&edges, edgeSeen, b.Directory, callerID, calleeID, ct)
		}
	}

	// ── CallContains edges: type → type of a field it holds.
	// A field def with a non-empty TypeRef means the owning type contains another
	// type. After qualifyMembers, the field's symbol is Owner.field, so we look
	// up the owner and generate a contains edge from the owner to the field's type.
	for _, fs := range extracted {
		for _, d := range fs.Defs {
			if d.Kind != KindField || d.TypeRef == "" {
				continue
			}
			// Owner is the part before the dot in "Owner.field".
			ownerName := d.Symbol
			if i := strings.LastIndex(d.Symbol, "."); i >= 0 {
				ownerName = d.Symbol[:i]
			} else {
				continue // unqualified field, skip
			}
			ownerID := idx.resolve(ownerName, d.Package)
			if ownerID == 0 {
				continue
			}
			// Resolve field's TypeRef as a symbol in the same package first.
			fieldTypeID := idx.resolve(d.TypeRef, d.Package)
			if fieldTypeID == 0 || fieldTypeID == ownerID {
				continue
			}
			addEdge(&edges, edgeSeen, b.Directory, ownerID, fieldTypeID, CallContains)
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

// ingestModuleNodes creates a KindModule node for every import that does not name
// a workspace symbol, and registers it in idx.
func (b *Builder) ingestModuleNodes(extracted []*FileSymbols, idx *symbolIndex) error {
	var modNodes []CallNode
	var modKeys []nodeKey
	seen := make(map[string]struct{})
	for _, fs := range extracted {
		for _, ref := range fs.Refs {
			if ref.RefKind != "reference.import" {
				continue
			}
			if _, dup := seen[ref.Name]; dup {
				continue
			}
			if idx.resolve(ref.Name, ref.Package) != 0 {
				continue
			}
			seen[ref.Name] = struct{}{}
			modNodes = append(modNodes, CallNode{
				Directory: b.Directory,
				Package:   ref.Name,
				Symbol:    ref.Name,
				FilePath:  fs.RelPath,
				Line:      ref.Line,
				Kind:      KindModule,
			})
			modKeys = append(modKeys, nodeKey{ref.Name, ref.Name})
		}
	}
	modIDs, err := b.Store.UpsertNodesBatch(modNodes)
	if err != nil {
		return err
	}
	for i, key := range modKeys {
		idx.add(key, modIDs[i])
	}
	return nil
}

// buildCallerIndex returns defs sorted by StartByte, reusing buf as the backing
// array so callers amortise the copy across many files instead of allocating a
// fresh slice for every file.
func buildCallerIndex(defs []SymbolDef, buf []SymbolDef) []SymbolDef {
	out := append(buf, defs...)
	// Stable so that definitions sharing a start byte keep source order, which is
	// what makes findCallerID's choice between them reproducible.
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].StartByte < out[j].StartByte
	})
	return out
}

// findCallerID returns the id of the innermost definition enclosing ref.
//
// defs is sorted by StartByte, so every candidate sits at or before the insertion
// point for ref, and the innermost one is the last of them that still extends past
// ref. Walking back from the insertion point finds it without touching the
// definitions that come after — the linear scan did the sort and then ignored it,
// costing O(refs x defs) per file.
func findCallerID(ref SymbolRef, defs []SymbolDef, idx *symbolIndex) int64 {
	i := sort.Search(len(defs), func(i int) bool { return defs[i].StartByte > ref.StartByte })
	for i--; i >= 0; i-- {
		if ref.StartByte < defs[i].EndByte {
			return idx.byKey[nodeKey{defs[i].Package, defs[i].Symbol}]
		}
	}
	return 0
}

type nodeKey struct {
	pkg    string
	symbol string
}

type edgeKey struct {
	caller, callee int64
	callType       CallType
}

// symbolIndex answers the three lookups edge resolution needs in constant time.
//
// The by-name and method tables exist because the fallbacks used to scan: one
// walked every node in the workspace for each unresolved reference, the other
// every symbol in a package. Both also returned whichever match Go's map
// iteration happened to yield first, so the same sources produced a different
// graph on every build.
type symbolIndex struct {
	byKey map[nodeKey]int64
	// byPkg is (package -> symbol -> id), the same content as byKey grouped for
	// per-package questions.
	byPkg map[string]map[string]int64
	// byName is (symbol -> id) across all packages, first registration winning.
	byName map[string]int64
	// methodsByPkg is (package -> method name -> id of Type.method), for resolving
	// a selector call whose receiver type is unknown.
	methodsByPkg map[string]map[string]int64
}

func newSymbolIndex() *symbolIndex {
	return &symbolIndex{
		byKey:        make(map[nodeKey]int64),
		byPkg:        make(map[string]map[string]int64),
		byName:       make(map[string]int64),
		methodsByPkg: make(map[string]map[string]int64),
	}
}

func (x *symbolIndex) add(key nodeKey, id int64) {
	x.byKey[key] = id
	if x.byPkg[key.pkg] == nil {
		x.byPkg[key.pkg] = make(map[string]int64)
	}
	x.byPkg[key.pkg][key.symbol] = id
	if _, ok := x.byName[key.symbol]; !ok {
		x.byName[key.symbol] = id
	}
	if i := strings.LastIndex(key.symbol, "."); i >= 0 {
		method := key.symbol[i+1:]
		if x.methodsByPkg[key.pkg] == nil {
			x.methodsByPkg[key.pkg] = make(map[string]int64)
		}
		if _, ok := x.methodsByPkg[key.pkg][method]; !ok {
			x.methodsByPkg[key.pkg][method] = id
		}
	}
}

// resolve finds the symbol a name denotes: in the reference's own package first,
// then anywhere in the workspace.
func (x *symbolIndex) resolve(name, pkg string) int64 {
	if id, ok := x.byKey[nodeKey{pkg, name}]; ok {
		return id
	}
	return x.byName[name]
}

func (x *symbolIndex) resolveCallTarget(name, pkg string) int64 {
	if id := x.resolve(name, pkg); id != 0 {
		return id
	}
	// Selector call Type.Method with no matching symbol: fall back to a method of
	// that name declared on some type in the same package.
	if i := strings.LastIndex(name, "."); i >= 0 {
		method := name[i+1:]
		if id := x.resolve(method, pkg); id != 0 {
			return id
		}
		return x.methodsByPkg[pkg][method]
	}
	return 0
}

func addEdge(edges *[]CallEdge, seen map[edgeKey]struct{}, directory string, callerID, calleeID int64, ct CallType) {
	key := edgeKey{callerID, calleeID, ct}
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
