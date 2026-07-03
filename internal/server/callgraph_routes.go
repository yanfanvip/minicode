package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/prasenjeet-symon/minicode/internal/callgraph"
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

	ws, err := s.workspace(dir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	s.cgBuildMu.Lock()
	if s.cgBuildRunning {
		s.cgBuildMu.Unlock()
		writeJSON(w, http.StatusConflict, map[string]any{
			"running":   true,
			"directory": s.cgBuildDir,
		})
		return
	}
	s.cgBuildRunning = true
	s.cgBuildDir = dir
	s.cgBuildMu.Unlock()

	if input.Rebuild {
		if err := ws.CallgraphStore.DeleteNodesByDirectory(dir); err != nil {
			s.cgBuildMu.Lock()
			s.cgBuildRunning = false
			s.cgBuildDir = ""
			s.cgBuildMu.Unlock()
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}

	go func(store *callgraph.Store) {
		defer func() {
			if r := recover(); r != nil {
				slog.Error("callgraph build panicked", "dir", dir, "recover", r)
			}
			s.cgBuildMu.Lock()
			s.cgBuildRunning = false
			s.cgBuildDir = ""
			s.cgBuildMu.Unlock()
			s.bus.Publish("callgraph.built", map[string]string{"directory": dir})
			s.bus.Publish("callgraph.updated", map[string]string{"directory": dir, "scope": "full"})
		}()

		builder := callgraph.NewBuilder(store, dir)
		result, err := builder.Run(context.Background())
		if err != nil {
			slog.Error("callgraph build failed", "dir", dir, "err", err)
			return
		}
		slog.Info("callgraph build finished",
			"dir", dir,
			"files", result.FilesProcessed,
			"nodes", result.NodesUpserted,
			"edges", result.EdgesAdded,
			"errors", len(result.Errors),
		)
	}(ws.CallgraphStore)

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

	nodes, err := ws.CallgraphStore.ListNodesByDirectory(ws.Dir, pkg, callgraph.NodeKind(kind))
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
	rawEdges, err := ws.CallgraphStore.ListEdgesByDirectory(ws.Dir)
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
