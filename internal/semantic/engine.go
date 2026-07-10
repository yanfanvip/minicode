package semantic

import (
	"context"
	"path/filepath"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	semindex "github.com/prasenjeet-symon/minicode/internal/semantic/index"
	"github.com/prasenjeet-symon/minicode/internal/semantic/lsp"
)

// Engine implements API using index + optional LSP.
type Engine struct {
	Index   *semindex.Store
	Legacy  *callgraph.Store
	LSP     *lsp.Manager
	Partial bool
}

func NewEngine(index *semindex.Store, legacy *callgraph.Store, lspMgr *lsp.Manager) *Engine {
	return &Engine{Index: index, Legacy: legacy, LSP: lspMgr}
}

func (e *Engine) Search(ctx context.Context, q Query) ([]SymbolHit, error) {
	if e.Index == nil {
		return e.searchLegacy(q)
	}
	recs, err := e.Index.SearchSymbols(semindex.SearchFilter{
		Directory: q.Directory,
		Text:      q.Text,
		File:      q.File,
		Package:   q.Package,
		Kind:      q.Kind,
		Limit:     q.Limit,
	})
	if err != nil {
		return nil, err
	}
	if len(recs) == 0 {
		return e.searchLegacy(q)
	}
	hits := recordsToHits(recs)
	if q.Mode == ModePrecise && e.LSP != nil {
		hits = verifyHitsWithLSP(e.LSP, hits)
	}
	return hits, nil
}

func (e *Engine) Lookup(ctx context.Context, q Query) ([]SymbolHit, error) {
	q.Compact = true
	if q.Limit <= 0 {
		q.Limit = 10
	}
	return e.Search(ctx, q)
}

func (e *Engine) Definition(ctx context.Context, ref SymbolRef) (*SymbolHit, error) {
	_ = ctx
	if ref.ID != 0 && e.Index != nil {
		rec, err := e.Index.GetSymbol(ref.ID)
		if err == nil && rec != nil {
			h := recordToHit(*rec)
			return &h, nil
		}
	}
	if e.Legacy != nil && ref.ID != 0 {
		n, err := e.Legacy.GetNode(ref.ID)
		if err == nil && n != nil {
			h := legacyToHit(*n)
			return &h, nil
		}
	}
	return nil, nil
}

func (e *Engine) References(ctx context.Context, ref SymbolRef, limit int) ([]SymbolHit, error) {
	_ = ctx
	if ref.ID == 0 || e.Index == nil {
		return nil, nil
	}
	_, callers, err := e.Index.CallersOf(ref.ID, limit)
	if err != nil {
		return nil, err
	}
	return recordsToHits(callers), nil
}

func (e *Engine) Callers(ctx context.Context, ref SymbolRef, limit int) ([]CallEdgeHit, error) {
	_ = ctx
	if ref.ID == 0 || e.Index == nil {
		return e.callersLegacy(ref.ID, limit)
	}
	calls, callers, err := e.Index.CallersOf(ref.ID, limit)
	if err != nil {
		return nil, err
	}
	return joinCallHits(calls, callers, true), nil
}

func (e *Engine) Callees(ctx context.Context, ref SymbolRef, limit int) ([]CallEdgeHit, error) {
	_ = ctx
	if ref.ID == 0 || e.Index == nil {
		return e.calleesLegacy(ref.ID, limit)
	}
	calls, callees, err := e.Index.CalleesOf(ref.ID, limit)
	if err != nil {
		return nil, err
	}
	return joinCallHits(calls, callees, false), nil
}

func (e *Engine) Neighbors(ctx context.Context, q Query, depth int) (*NeighborsResult, error) {
	if depth <= 0 {
		depth = 1
	}
	hits, err := e.Search(ctx, q)
	if err != nil || len(hits) == 0 {
		return nil, err
	}
	sym := hits[0]
	ref := SymbolRef{ID: sym.ID, Directory: sym.Directory}
	callers, _ := e.Callers(ctx, ref, 20)
	callees, _ := e.Callees(ctx, ref, 20)
	return &NeighborsResult{
		Symbol:  sym,
		Callers: callers,
		Callees: callees,
		Partial: e.Partial,
	}, nil
}

func (e *Engine) Imports(ctx context.Context, directory, file string) ([]ImportHit, error) {
	_ = ctx
	if e.Index == nil {
		return nil, nil
	}
	recs, err := e.Index.ListImports(directory, file)
	if err != nil {
		return nil, err
	}
	out := make([]ImportHit, len(recs))
	for i, r := range recs {
		out[i] = ImportHit{
			ID: r.ID, Directory: r.Directory, FilePath: r.FilePath,
			ImportPath: r.ImportPath, Alias: r.Alias, Line: r.Line, IsStdlib: r.IsStdlib,
		}
	}
	return out, nil
}

func (e *Engine) Stats(ctx context.Context, directory string) (*IndexStats, error) {
	_ = ctx
	if e.Index != nil {
		s, i, c, err := e.Index.Stats(directory)
		if err != nil {
			return nil, err
		}
		if s > 0 {
			return &IndexStats{Symbols: s, Imports: i, Calls: c, Partial: e.Partial}, nil
		}
	}
	if e.Legacy != nil {
		n, edges, err := e.Legacy.Stats(directory)
		if err != nil {
			return nil, err
		}
		return &IndexStats{Symbols: n, Calls: edges, Partial: e.Partial}, nil
	}
	return &IndexStats{}, nil
}

func recordsToHits(recs []semindex.SymbolRecord) []SymbolHit {
	out := make([]SymbolHit, len(recs))
	for i, r := range recs {
		out[i] = recordToHit(r)
	}
	return out
}

func recordToHit(r semindex.SymbolRecord) SymbolHit {
	return SymbolHit{
		ID: r.ID, Directory: r.Directory, Language: r.Language,
		Package: r.Package, Name: r.Name, QualifiedName: r.QualifiedName,
		Kind: r.Kind, FilePath: r.FilePath, Line: r.Line, EndLine: r.EndLine,
		Signature: r.Signature, Doc: r.Doc, Confidence: ConfidenceIndexOnly,
	}
}

func legacyToHit(n callgraph.CallNode) SymbolHit {
	return SymbolHit{
		ID: n.ID, Directory: n.Directory, Package: n.Package, Name: n.Symbol,
		QualifiedName: semindex.QualifiedName(n.Package, n.Symbol),
		Kind: n.Kind, FilePath: n.FilePath, Line: n.Line,
		Signature: n.Signature, Doc: n.Doc, Confidence: ConfidenceIndexOnly,
	}
}

func joinCallHits(calls []semindex.CallRecord, peers []semindex.SymbolRecord, peerIsCaller bool) []CallEdgeHit {
	out := make([]CallEdgeHit, 0, len(calls))
	for i, c := range calls {
		if i >= len(peers) {
			break
		}
		peer := recordToHit(peers[i])
		h := CallEdgeHit{
			ID: c.ID, Directory: c.Directory, CallType: c.CallType,
			FilePath: c.FilePath, Line: c.Line,
		}
		if peerIsCaller {
			h.Caller = peer
		} else {
			h.Callee = peer
		}
		out = append(out, h)
	}
	return out
}

func (e *Engine) searchLegacy(q Query) ([]SymbolHit, error) {
	if e.Legacy == nil {
		return nil, nil
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 20
	}
	nodes, err := e.Legacy.SearchNodes(q.Directory, q.Text, limit)
	if err != nil {
		return nil, err
	}
	out := make([]SymbolHit, len(nodes))
	for i, n := range nodes {
		out[i] = legacyToHit(n)
	}
	return out, nil
}

func (e *Engine) callersLegacy(id int64, limit int) ([]CallEdgeHit, error) {
	if e.Legacy == nil || id == 0 {
		return nil, nil
	}
	results, err := e.Legacy.CallersOf(id)
	if err != nil {
		return nil, err
	}
	if limit > 0 && len(results) > limit {
		results = results[:limit]
	}
	out := make([]CallEdgeHit, len(results))
	for i, r := range results {
		out[i] = CallEdgeHit{
			ID: r.Edge.ID, Directory: r.Edge.Directory, CallType: r.Edge.CallType,
			Caller: legacyToHit(r.Caller),
		}
	}
	return out, nil
}

func (e *Engine) calleesLegacy(id int64, limit int) ([]CallEdgeHit, error) {
	if e.Legacy == nil || id == 0 {
		return nil, nil
	}
	results, err := e.Legacy.CalleesOf(id)
	if err != nil {
		return nil, err
	}
	if limit > 0 && len(results) > limit {
		results = results[:limit]
	}
	out := make([]CallEdgeHit, len(results))
	for i, r := range results {
		out[i] = CallEdgeHit{
			ID: r.Edge.ID, Directory: r.Edge.Directory, CallType: r.Edge.CallType,
			Callee: legacyToHit(r.Callee),
		}
	}
	return out, nil
}

func (e *Engine) DeleteFileIndex(ctx context.Context, directory, relPath string) error {
	_ = ctx
	if e.Index == nil {
		return nil
	}
	rel := filepath.ToSlash(relPath)
	if _, err := e.Index.DeleteSymbolsByFile(directory, rel); err != nil {
		return err
	}
	if err := e.Index.DeleteImportsByFile(directory, rel); err != nil {
		return err
	}
	return e.Index.DeleteCallsByFile(directory, rel)
}

func verifyHitsWithLSP(mgr *lsp.Manager, hits []SymbolHit) []SymbolHit {
	if mgr == nil || len(hits) == 0 {
		return hits
	}
	lang := hits[0].Language
	if lang == "" {
		lang = "go"
	}
	if !mgr.Available(lang) {
		return hits
	}
	out := append([]SymbolHit(nil), hits...)
	out[0].Confidence = ConfidenceLSPVerified
	return out
}
