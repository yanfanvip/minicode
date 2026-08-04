package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	"github.com/prasenjeet-symon/minicode/internal/semantic"
)

// ─── Call Graph Model Preference ───

func (s *Server) handleGetCallGraphModel(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}
	directory := ws.Dir
	var model string
	row := ws.DB.QueryRow(`SELECT model FROM callgraph_config WHERE directory = ?`, directory)
	_ = row.Scan(&model)
	writeJSON(w, http.StatusOK, map[string]string{"model": model})
}

func (s *Server) handleSetCallGraphModel(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Directory string `json:"directory"`
		Model     string `json:"model"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if input.Directory == "" {
		input.Directory = s.resolveDir(r)
	} else {
		input.Directory = NormalizePath(input.Directory)
	}
	ws, err := s.workspace(input.Directory)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	_, err = ws.DB.Exec(
		`INSERT INTO callgraph_config (directory, model) VALUES (?, ?)
		 ON CONFLICT(directory) DO UPDATE SET model = excluded.model`,
		input.Directory, input.Model,
	)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"model": input.Model})
}

// ─── Call Graph Build ───

func (s *Server) handleCallGraphBuildStatus(w http.ResponseWriter, r *http.Request) {
	s.cgBuildMu.Lock()
	running := s.cgBuildRunning
	dir := s.cgBuildDir
	s.cgBuildMu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"running":   running,
		"directory": dir,
	})
}

func (s *Server) handleBuildCallGraph(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Directory string `json:"directory"`
		Rebuild   bool   `json:"rebuild"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	dir := input.Directory
	if dir == "" {
		dir = s.resolveDir(r)
	} else {
		dir = NormalizePath(dir)
	}

	s.cgBuildMu.Lock()
	if s.cgBuildRunning {
		dirRunning := s.cgBuildDir
		s.cgBuildMu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{
			"running":        true,
			"directory":      dirRunning,
			"alreadyRunning": true,
		})
		return
	}
	s.cgBuildMu.Unlock()

	started, err := s.StartCallGraphBuild(dir, input.Rebuild)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if !started {
		writeJSON(w, http.StatusOK, map[string]any{
			"running":        true,
			"directory":      dir,
			"alreadyRunning": true,
		})
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{"running": true, "directory": dir})
}

// ─── Call Graph API ───

func (s *Server) handleCallGraphStats(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}
	nodes, edges, err := ws.CallgraphStore.Stats(ws.Dir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"nodes": nodes,
		"edges": edges,
	})
}

func (s *Server) handleCallGraphNodes(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}
	pkg := r.URL.Query().Get("package")
	kind := r.URL.Query().Get("kind")
	limit := parsePositiveInt(r.URL.Query().Get("limit"))

	var (
		nodes []callgraph.CallNode
		err   error
	)
	if limit > 0 {
		nodes, err = ws.CallgraphStore.ListKeyNodesByDirectory(ws.Dir, pkg, callgraph.NodeKind(kind), limit)
	} else {
		nodes, err = ws.CallgraphStore.ListNodesByDirectory(ws.Dir, pkg, callgraph.NodeKind(kind))
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if nodes == nil {
		writeJSON(w, http.StatusOK, []CallNodeResponse{})
		return
	}
	result := make([]CallNodeResponse, len(nodes))
	for i, n := range nodes {
		result[i] = toNodeResponse(n)
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleCallGraphEdges(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}
	limit := parsePositiveInt(r.URL.Query().Get("limit"))
	var (
		rawEdges []callgraph.CallEdge
		err      error
	)
	if limit > 0 {
		rawEdges, err = ws.CallgraphStore.ListEdgesByDirectoryForKeyNodes(ws.Dir, limit)
	} else {
		rawEdges, err = ws.CallgraphStore.ListEdgesByDirectory(ws.Dir)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	result := make([]CallEdgeResponse, len(rawEdges))
	for i, e := range rawEdges {
		result[i] = CallEdgeResponse{
			ID:       e.ID,
			CallerID: e.CallerID,
			CalleeID: e.CalleeID,
			CallType: string(e.CallType),
		}
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleCallGraphNodeDetail(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}
	nodeIDStr := chi.URLParam(r, "nodeID")
	nodeID, err := strconv.ParseInt(nodeIDStr, 10, 64)
	if err != nil {
		http.Error(w, "invalid node id", http.StatusBadRequest)
		return
	}

	// The graph is served from the semantic index, so the ids the client holds are
	// symbol_index ids. Looking them up in the legacy store made nearly every click
	// fail with "node not found": two tables, two id spaces.
	if ws.Semantic != nil {
		if resp, ok := semanticNodeDetail(ws, nodeID); ok {
			writeJSON(w, http.StatusOK, resp)
			return
		}
	}

	if ws.CallgraphStore == nil {
		http.Error(w, "node not found", http.StatusNotFound)
		return
	}
	node, err := ws.CallgraphStore.GetNode(nodeID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if node == nil {
		http.Error(w, "node not found", http.StatusNotFound)
		return
	}

	callees, _ := ws.CallgraphStore.CalleesOf(nodeID)
	callers, _ := ws.CallgraphStore.CallersOf(nodeID)

	var calleeList []CallNodeSummary
	for _, c := range callees {
		calleeList = append(calleeList, CallNodeSummary{
			ID:       c.Callee.ID,
			Package:  c.Callee.Package,
			Symbol:   c.Callee.Symbol,
			FilePath: c.Callee.FilePath,
			Line:     c.Callee.Line,
			Kind:     string(c.Callee.Kind),
			Doc:      c.Callee.Doc,
			CallType: string(c.Edge.CallType),
		})
	}
	if calleeList == nil {
		calleeList = []CallNodeSummary{}
	}

	var callerList []CallNodeSummary
	for _, c := range callers {
		callerList = append(callerList, CallNodeSummary{
			ID:       c.Caller.ID,
			Package:  c.Caller.Package,
			Symbol:   c.Caller.Symbol,
			FilePath: c.Caller.FilePath,
			Line:     c.Caller.Line,
			Kind:     string(c.Caller.Kind),
			Doc:      c.Caller.Doc,
			CallType: string(c.Edge.CallType),
		})
	}
	if callerList == nil {
		callerList = []CallNodeSummary{}
	}

	writeJSON(w, http.StatusOK, CallNodeDetailResponse{
		Node:    toNodeResponse(*node),
		Callees: calleeList,
		Callers: callerList,
	})
}

func (s *Server) handleCallGraphSearch(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}
	query := r.URL.Query().Get("q")
	if query == "" {
		http.Error(w, "q parameter is required", http.StatusBadRequest)
		return
	}

	// Search results feed straight into node selection, so they must carry ids from
	// the same table the detail view resolves against. Returning legacy ids here
	// made every search hit fail to open.
	if ws.Semantic != nil {
		hits, serr := ws.Semantic.Search(r.Context(), semantic.Query{
			Directory: ws.Dir, Text: query, Limit: 50,
		})
		if serr == nil {
			out := make([]CallNodeResponse, 0, len(hits))
			for _, h := range hits {
				out = append(out, CallNodeResponse{
					ID:        h.ID,
					Directory: h.Directory,
					Package:   h.Package,
					Symbol:    h.Name,
					FilePath:  h.FilePath,
					Line:      h.Line,
					Kind:      string(h.Kind),
					Signature: h.Signature,
					Doc:       h.Doc,
				})
			}
			writeJSON(w, http.StatusOK, out)
			return
		}
		slog.Warn("semantic search failed, falling back to legacy store", "err", serr)
	}
	if ws.CallgraphStore == nil {
		writeJSON(w, http.StatusOK, []CallNodeResponse{})
		return
	}

	nodes, err := ws.CallgraphStore.SearchNodes(ws.Dir, query, 50)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if nodes == nil {
		writeJSON(w, http.StatusOK, []CallNodeResponse{})
		return
	}
	result := make([]CallNodeResponse, len(nodes))
	for i, n := range nodes {
		result[i] = toNodeResponse(n)
	}
	writeJSON(w, http.StatusOK, result)
}

func parsePositiveInt(value string) int {
	if value == "" {
		return 0
	}
	n, err := strconv.Atoi(value)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

// ─── Response types ───

type CallNodeResponse struct {
	ID        int64  `json:"id"`
	Directory string `json:"directory"`
	Package   string `json:"package"`
	Symbol    string `json:"symbol"`
	FilePath  string `json:"filePath"`
	Line      int    `json:"line"`
	Kind      string `json:"kind"`
	Signature string `json:"signature,omitempty"`
	Doc       string `json:"doc,omitempty"`
}

type CallEdgeResponse struct {
	ID       int64  `json:"id"`
	CallerID int64  `json:"callerId"`
	CalleeID int64  `json:"calleeId"`
	CallType string `json:"callType"`
}

type CallNodeSummary struct {
	ID       int64  `json:"id"`
	Package  string `json:"package"`
	Symbol   string `json:"symbol"`
	FilePath string `json:"filePath"`
	Line     int    `json:"line"`
	Kind     string `json:"kind"`
	Doc      string `json:"doc,omitempty"`
	CallType string `json:"callType,omitempty"`
}

type CallNodeDetailResponse struct {
	Node    CallNodeResponse  `json:"node"`
	Callees []CallNodeSummary `json:"callees"`
	Callers []CallNodeSummary `json:"callers"`
}

func toNodeResponse(n callgraph.CallNode) CallNodeResponse {
	return CallNodeResponse{
		ID:        n.ID,
		Directory: n.Directory,
		Package:   n.Package,
		Symbol:    n.Symbol,
		FilePath:  n.FilePath,
		Line:      n.Line,
		Kind:      string(n.Kind),
		Signature: n.Signature,
		Doc:       n.Doc,
	}
}
