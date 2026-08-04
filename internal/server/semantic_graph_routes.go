package server

import (
	"net/http"
	"strconv"

	semindex "github.com/prasenjeet-symon/minicode/internal/semantic/index"
)

// Graph explorer served from the semantic index.
//
// The older /callgraph/nodes + /callgraph/edges pair reads the legacy store and
// needs two round trips the client then joins. This returns nodes, edges and
// relationships together from the semantic index, which carries the analysis
// dimensions the visualisation encodes: kind, visibility and reachability flags.

// GraphNodeResponse is one symbol as the graph draws it.
type GraphNodeResponse struct {
	ID        int64  `json:"id"`
	Symbol    string `json:"symbol"`
	Package   string `json:"package"`
	Kind      string `json:"kind"`
	FilePath  string `json:"filePath"`
	Line      int    `json:"line"`
	Signature string `json:"signature,omitempty"`
	Doc       string `json:"doc,omitempty"`
	Language  string `json:"language,omitempty"`
	Degree    int    `json:"degree"`
	// Exported drives the node outline: a private symbol's callers must all be
	// inside this workspace, an exported one's need not be.
	Exported bool `json:"exported"`
	// Reachability markers. These are why a symbol is or is not a removal
	// candidate, so the graph can show it rather than hiding the reasoning.
	EntryPoint      bool `json:"entryPoint,omitempty"`
	TestSymbol      bool `json:"testSymbol,omitempty"`
	AddressTaken    bool `json:"addressTaken,omitempty"`
	InterfaceMethod bool `json:"interfaceMethod,omitempty"`
	Unreferenced    bool `json:"unreferenced,omitempty"`
}

// GraphEdgeResponse is a call edge or an implementation relationship.
type GraphEdgeResponse struct {
	Source int64 `json:"source"`
	Target int64 `json:"target"`
	// Kind is a call type ("direct", "uses", ...) or "implementation".
	Kind string `json:"kind"`
	// FromTest marks an occurrence that only exists in test code.
	FromTest bool `json:"fromTest,omitempty"`
}

// SemanticGraphResponse is one round trip's worth of graph.
type SemanticGraphResponse struct {
	Nodes []GraphNodeResponse `json:"nodes"`
	Edges []GraphEdgeResponse `json:"edges"`
	// Total is how many symbols exist before the display cap.
	Total int `json:"total"`
	// Capped reports that Nodes is the most-connected subset, not everything.
	Capped bool `json:"capped"`
}

func (s *Server) handleSemanticGraph(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}
	if ws.Semantic == nil {
		http.Error(w, "semantic index unavailable", http.StatusServiceUnavailable)
		return
	}
	q := r.URL.Query()
	limit := parsePositiveInt(q.Get("limit"))
	if limit <= 0 {
		limit = 300
	}
	includeTests, _ := strconv.ParseBool(q.Get("include_tests"))

	store := ws.Semantic.IndexStore()
	syms, err := store.ListGraphSymbols(ws.Dir, q.Get("package"), q.Get("kind"), limit, includeTests)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Unreferenced symbols are marked here rather than recomputed client-side, so
	// the graph and the unreferenced report always agree.
	unref := map[int64]struct{}{}
	if cands, err := store.UnreferencedSymbols(ws.Dir, nil, 500); err == nil {
		for _, c := range cands {
			unref[c.ID] = struct{}{}
		}
	}

	ids := make([]int64, 0, len(syms))
	nodes := make([]GraphNodeResponse, 0, len(syms))
	for _, g := range syms {
		ids = append(ids, g.ID)
		_, isUnref := unref[g.ID]
		nodes = append(nodes, GraphNodeResponse{
			ID: g.ID, Symbol: g.Name, Package: g.Package, Kind: string(g.Kind),
			FilePath: g.FilePath, Line: g.Line, Signature: g.Signature, Doc: g.Doc,
			Language: g.Language, Degree: g.Degree,
			Exported:        g.Visibility == semindex.VisibilityExported,
			EntryPoint:      g.Flags.Has(semindex.FlagEntryPoint),
			TestSymbol:      g.Flags.Has(semindex.FlagTestSymbol),
			AddressTaken:    g.Flags.Has(semindex.FlagAddressTaken),
			InterfaceMethod: g.Flags.Has(semindex.FlagInterfaceMethod),
			Unreferenced:    isUnref,
		})
	}

	raw, err := store.InducedEdges(ws.Dir, ids)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	edges := make([]GraphEdgeResponse, 0, len(raw))
	for _, e := range raw {
		edges = append(edges, GraphEdgeResponse{
			Source: e.CallerID, Target: e.CalleeID, Kind: e.Kind,
			FromTest: e.Roles.Has(semindex.RoleTest),
		})
	}

	total := len(nodes)
	if indexed, _, _, err := store.Stats(ws.Dir); err == nil {
		total = indexed
	}
	writeJSON(w, http.StatusOK, SemanticGraphResponse{
		Nodes: nodes, Edges: edges, Total: total, Capped: total > len(nodes),
	})
}

// handleSemanticUnreferenced returns removal candidates with their caveats.
func (s *Server) handleSemanticUnreferenced(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}
	if ws.Semantic == nil {
		http.Error(w, "semantic index unavailable", http.StatusServiceUnavailable)
		return
	}
	limit := parsePositiveInt(r.URL.Query().Get("limit"))
	kind := r.URL.Query().Get("kind")
	var kinds []string
	if kind != "" {
		kinds = []string{kind}
	}
	res, err := ws.Semantic.Unreferenced(r.Context(), ws.Dir, kinds, limit)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// handleSemanticModule groups the files that make up a named area.
func (s *Server) handleSemanticModule(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}
	if ws.Semantic == nil {
		http.Error(w, "semantic index unavailable", http.StatusServiceUnavailable)
		return
	}
	query := r.URL.Query().Get("q")
	if query == "" {
		http.Error(w, "q is required", http.StatusBadRequest)
		return
	}
	res, err := ws.Semantic.Module(r.Context(), ws.Dir, query, parsePositiveInt(r.URL.Query().Get("limit")))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// semanticNodeDetail builds node detail from the semantic index.
//
// The graph, search and detail views must all resolve ids against the same table.
// They did not: the graph moved to the semantic index while detail stayed on the
// legacy store, so the ids never matched.
func semanticNodeDetail(ws *WorkspaceHandle, nodeID int64) (CallNodeDetailResponse, bool) {
	store := ws.Semantic.IndexStore()
	rec, err := store.GetSymbol(nodeID)
	if err != nil || rec == nil {
		return CallNodeDetailResponse{}, false
	}

	summaries := func(edges []semindex.CallRecord, peers []semindex.SymbolRecord) []CallNodeSummary {
		out := make([]CallNodeSummary, 0, len(peers))
		for i, peer := range peers {
			callType := ""
			if i < len(edges) {
				callType = string(edges[i].CallType)
			}
			out = append(out, CallNodeSummary{
				ID:       peer.ID,
				Package:  peer.Package,
				Symbol:   peer.Name,
				FilePath: peer.FilePath,
				Line:     peer.Line,
				Kind:     string(peer.Kind),
				Doc:      peer.Doc,
				CallType: callType,
			})
		}
		return out
	}

	calleeEdges, callees, _ := store.CalleesOf(nodeID, 50)
	callerEdges, callers, _ := store.CallersOf(nodeID, 50)

	return CallNodeDetailResponse{
		Node: CallNodeResponse{
			ID:        rec.ID,
			Directory: rec.Directory,
			Package:   rec.Package,
			Symbol:    rec.Name,
			FilePath:  rec.FilePath,
			Line:      rec.Line,
			Kind:      string(rec.Kind),
			Signature: rec.Signature,
			Doc:       rec.Doc,
		},
		Callees: summaries(calleeEdges, callees),
		Callers: summaries(callerEdges, callers),
	}, true
}
