package server

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/docindex"
	"github.com/prasenjeet-symon/minicode/internal/git"
	"github.com/prasenjeet-symon/minicode/internal/memory"
	"github.com/prasenjeet-symon/minicode/internal/note"
	"github.com/prasenjeet-symon/minicode/internal/paths"
	"github.com/prasenjeet-symon/minicode/internal/plan"
	"github.com/prasenjeet-symon/minicode/internal/semantic"
	"github.com/prasenjeet-symon/minicode/internal/session"
	"github.com/prasenjeet-symon/minicode/internal/task"
	"github.com/prasenjeet-symon/minicode/internal/tool"
)

// WorkspaceHandle holds per-project databases, stores, and tools.
type WorkspaceHandle struct {
	Dir string
	DB  *db.DB

	Store          *session.Store
	PlanStore      *plan.Store
	TaskStore      *task.Store
	NoteStore      *note.Store
	CallgraphStore *callgraph.Store
	Semantic       *semantic.Service
	DocindexStore  *docindex.Store
	Tools          *tool.Registry
	HistoryTool    *tool.HistoryTool

	memMu sync.Mutex
	mem   *memory.Memory
}

// MemoryOpener opens agentic memory for a workspace when enabled.
type MemoryOpener func(workspace string) (*memory.Memory, error)

// DocEmbedderOpener resolves the embedding provider used for doc semantic search.
type DocEmbedderOpener func() (docindex.Embedder, error)

// WorkspacePool lazily opens workspace resources keyed by directory path.
type WorkspacePool struct {
	mu          sync.Mutex
	handles     map[string]*WorkspaceHandle
	loading     map[string]chan struct{} // signals when an in-progress open completes
	openMem     MemoryOpener
	docEmbedder DocEmbedderOpener
}

func NewWorkspacePool(openMem MemoryOpener, docEmbedder DocEmbedderOpener) *WorkspacePool {
	return &WorkspacePool{
		handles:     make(map[string]*WorkspaceHandle),
		openMem:     openMem,
		docEmbedder: docEmbedder,
	}
}

func (p *WorkspacePool) Open(dir string) (*WorkspaceHandle, error) {
	dir = filepath.Clean(dir)
	if dir == "" {
		return nil, fmt.Errorf("workspace directory is required")
	}

	p.mu.Lock()
	if h, ok := p.handles[dir]; ok {
		p.mu.Unlock()
		return h, nil
	}
	p.mu.Unlock()

	return p.openNew(dir)
}

func (p *WorkspacePool) openNew(dir string) (*WorkspaceHandle, error) {
	if err := ValidateDir(dir); err != nil {
		return nil, err
	}

	dbPath := paths.WorkspaceDB(dir)
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, fmt.Errorf("create workspace state dir: %w", err)
	}
	if err := paths.EnsureStateDirs(dir); err != nil {
		return nil, fmt.Errorf("create workspace subdirs: %w", err)
	}
	if err := git.ProtectMinicodeState(dir); err != nil {
		slog.Warn("protect minicode git state", "dir", dir, "err", err)
	}

	database, err := db.Open(dbPath)
	if err != nil {
		return nil, fmt.Errorf("open workspace database: %w", err)
	}

	h := &WorkspaceHandle{
		Dir:            dir,
		DB:             database,
		Store:          session.NewStore(database),
		PlanStore:      plan.NewStore(database),
		TaskStore:      task.NewStore(database),
		NoteStore:      note.NewStore(database),
		CallgraphStore: callgraph.NewStore(database),
		Semantic:       semantic.NewService(database),
		DocindexStore:  docindex.NewStore(database),
	}
	h.Tools = buildWorkspaceTools(h, p, p.docEmbedderTool())

	if stuck, err := h.NoteStore.RecoverStuckNotes(); err != nil {
		slog.Warn("recover stuck notes", "workspace", dir, "err", err)
	} else if len(stuck) > 0 {
		slog.Info("recovered stuck notes", "workspace", dir, "count", len(stuck))
	}

	failedTasks, err := h.TaskStore.FailStuckTasks()
	if err != nil {
		slog.Warn("recover stuck tasks", "workspace", dir, "err", err)
	} else if len(failedTasks) > 0 {
		slog.Info("marked stuck tasks as failed", "workspace", dir, "count", len(failedTasks))
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if existing, ok := p.handles[dir]; ok {
		_ = database.Close()
		return existing, nil
	}
	p.handles[dir] = h
	slog.Info("workspace opened", "dir", dir, "db", dbPath)
	return h, nil
}

func (p *WorkspacePool) Memory(h *WorkspaceHandle) *memory.Memory {
	if p == nil || h == nil || p.openMem == nil {
		return nil
	}
	h.memMu.Lock()
	defer h.memMu.Unlock()
	if h.mem != nil {
		return h.mem
	}
	mem, err := p.openMem(h.Dir)
	if err != nil {
		slog.Warn("workspace memory unavailable", "workspace", h.Dir, "err", err)
		return nil
	}
	h.mem = mem
	return h.mem
}

func (p *WorkspacePool) InvalidateMemory() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, h := range p.handles {
		h.memMu.Lock()
		if h.mem != nil && h.mem.Store != nil {
			_ = h.mem.Store.Close()
		}
		h.mem = nil
		h.memMu.Unlock()
	}
}

// MemoryEnabled returns whether a workspace has an active memory instance.
func (p *WorkspacePool) MemoryEnabled(dir string) bool {
	p.mu.Lock()
	h, ok := p.handles[dir]
	p.mu.Unlock()
	if !ok || h == nil {
		return false
	}
	h.memMu.Lock()
	defer h.memMu.Unlock()
	return h.mem != nil && h.mem.Enabled()
}

func (p *WorkspacePool) CloseAll() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for dir, h := range p.handles {
		h.memMu.Lock()
		if h.mem != nil && h.mem.Store != nil {
			_ = h.mem.Store.Close()
		}
		h.mem = nil
		h.memMu.Unlock()
		if h.DB != nil {
			_ = h.DB.Close()
		}
		delete(p.handles, dir)
	}
}

func buildWorkspaceTools(h *WorkspaceHandle, p *WorkspacePool, docEmbedder tool.DocEmbedder) *tool.Registry {
	reg := tool.NewRegistry()
	reg.Register(tool.BashTool{})
	reg.Register(tool.ReadTool{})
	reg.Register(tool.WriteTool{})
	reg.Register(tool.EditTool{})
	reg.Register(tool.GlobTool{})
	reg.Register(tool.GrepTool{})
	reg.Register(tool.BreakdownTool{})
	reg.Register(tool.NewSubmitPlanTool(h.PlanStore))
	reg.Register(tool.NewReadPlanTool(h.PlanStore))
	reg.Register(tool.NewEditPlanTool(h.PlanStore))
	reg.Register(tool.NewCallGraphTool(h.Semantic, h.CallgraphStore))
	reg.Register(tool.NewSubmitDocIndexTool(h.DocindexStore))
	reg.Register(tool.NewProjectIndexTool(h.DocindexStore))
	docEmbedOK := docEmbedder != nil
	reg.Register(tool.NewProjectOverviewTool(tool.ProjectOverviewOpts{
		DocStore:    h.DocindexStore,
		Callgraph:   h.CallgraphStore,
		NoteStore:   h.NoteStore,
		Memory:      func() *memory.Memory { return p.Memory(h) },
		DocEmbedOK:  docEmbedOK,
		CallGraphOn: true,
	}))
	if docEmbedder != nil {
		reg.Register(tool.NewDocSearchTool(h.DocindexStore, docEmbedder, h.NoteStore))
		reg.Register(tool.NewDocRetrieveTool(h.DocindexStore, docEmbedder, h.NoteStore, h.Semantic))
	}
	reg.Register(tool.NewSaveInsightTool(h.NoteStore))
	hist := tool.NewHistoryTool(h.Store)
	h.HistoryTool = hist
	reg.Register(hist)
	return reg
}

func (p *WorkspacePool) docEmbedderTool() tool.DocEmbedder {
	if p == nil || p.docEmbedder == nil {
		return nil
	}
	opener := p.docEmbedder
	return func() (docindex.Embedder, error) {
		return opener()
	}
}

func (s *Server) openWorkspace(dir string) (*WorkspaceHandle, error) {
	if s.pool == nil {
		return nil, fmt.Errorf("workspace pool unavailable")
	}
	return s.pool.Open(dir)
}

func (s *Server) workspace(dir string) (*WorkspaceHandle, error) {
	h, err := s.openWorkspace(dir)
	if err != nil {
		return nil, err
	}
	s.scheduleCallGraphEnsureOnce(dir)
	s.scheduleDocIndexEnsureOnce(dir)
	s.ensureHistoryTool(h)
	return h, nil
}

func (s *Server) workspaceForRequest(r *http.Request) (*WorkspaceHandle, error) {
	return s.workspace(s.resolveDir(r))
}

func (s *Server) requestWorkspace(w http.ResponseWriter, r *http.Request) (*WorkspaceHandle, bool) {
	ws, err := s.workspaceForRequest(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return nil, false
	}
	return ws, true
}

// requestWorkspaceForSession resolves the workspace that owns sessionID when possible,
// falling back to the request workspace hint (query/header/default).
func (s *Server) requestWorkspaceForSession(w http.ResponseWriter, r *http.Request, sessionID session.SessionID) (*WorkspaceHandle, bool) {
	if sessionID != "" && s.pool != nil {
		if h := s.pool.WorkspaceForSession(sessionID); h != nil {
			return h, true
		}
	}
	return s.requestWorkspace(w, r)
}

func (s *Server) mustWorkspace(dir string) (*WorkspaceHandle, error) {
	return s.workspace(dir)
}

// StoreForSession finds the session store for an open workspace containing sessionID.
func (p *WorkspacePool) StoreForSession(sessionID session.SessionID) *session.Store {
	if h := p.WorkspaceForSession(sessionID); h != nil {
		return h.Store
	}
	return nil
}

// WorkspaceForSession returns the workspace handle that owns sessionID, if any.
func (p *WorkspacePool) WorkspaceForSession(sessionID session.SessionID) *WorkspaceHandle {
	if p == nil || sessionID == "" {
		return nil
	}
	p.mu.Lock()
	handles := make([]*WorkspaceHandle, 0, len(p.handles))
	for _, h := range p.handles {
		handles = append(handles, h)
	}
	p.mu.Unlock()
	for _, h := range handles {
		sess, err := h.Store.Get(sessionID)
		if err == nil && sess != nil {
			return h
		}
	}
	return nil
}

func (p *WorkspacePool) refreshAllMemories(ctx context.Context) error {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	handles := make([]*WorkspaceHandle, 0, len(p.handles))
	for _, h := range p.handles {
		handles = append(handles, h)
	}
	p.mu.Unlock()
	var firstErr error
	for _, h := range handles {
		mem := p.Memory(h)
		if mem == nil {
			continue
		}
		if err := mem.RefreshAll(ctx); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// ensureHistoryTool injects the IsRunning callback into the HistoryTool
// so it can report which sessions are actively running their agent loops.
func (s *Server) ensureHistoryTool(h *WorkspaceHandle) {
	if h.HistoryTool == nil {
		return
	}
	h.HistoryTool.SetIsRunning(func(sid session.SessionID) bool {
		s.mu.Lock()
		_, running := s.running[sid]
		s.mu.Unlock()
		return running
	})
}
