package server

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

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

	memMu sync.Mutex
	mem   *memory.Memory

	lastAccess time.Time // 最近一次被访问的时间
}

// MemoryOpener opens agentic memory for a workspace when enabled.
// It receives the workspace directory and the shared workspace database handle.
type MemoryOpener func(workspace string, workspaceDB *db.DB) (*memory.Memory, error)

// DocEmbedderOpener resolves the embedding provider used for doc semantic search.
type DocEmbedderOpener func() (docindex.Embedder, error)

// WorkspacePool lazily opens workspace resources keyed by directory path.
type WorkspacePool struct {
	mu          sync.Mutex
	handles     map[string]*WorkspaceHandle
	loading     map[string]chan struct{} // signals when an in-progress open completes
	openMem     MemoryOpener
	docEmbedder DocEmbedderOpener

	idleTimeout time.Duration // 不活跃超时时长，0 表示不自动关闭
	stopCh      chan struct{} // 停止后台清理 goroutine
	closed      bool          // pool 是否已关闭

	// activeDirs tracks directories with running agent loops.
	// reapIdle skips these even if lastAccess is stale, preventing
	// RecoverAllStuckMessages from corrupting in-flight tool state.
	activeDirs map[string]int // ref-counted: multiple loops can share a dir

	// terminalReaper, when set, is invoked on each idleReaper tick so the
	// terminal Manager can close its disconnected sessions without owning a
	// dedicated timer (reuses this existing tick).
	terminalReaper func()
}

// defaultIdleTimeout 是 workspace 不活跃超时的默认值。
const defaultIdleTimeout = 10 * time.Minute

func NewWorkspacePool(openMem MemoryOpener, docEmbedder DocEmbedderOpener) *WorkspacePool {
	p := &WorkspacePool{
		handles:     make(map[string]*WorkspaceHandle),
		openMem:     openMem,
		docEmbedder: docEmbedder,
		idleTimeout: defaultIdleTimeout,
		stopCh:      make(chan struct{}),
		activeDirs:  make(map[string]int),
	}
	go p.idleReaper()
	return p
}

func (p *WorkspacePool) Open(dir string) (*WorkspaceHandle, error) {
	dir = filepath.Clean(dir)
	if dir == "" {
		return nil, fmt.Errorf("workspace directory is required")
	}

	p.mu.Lock()
	if h, ok := p.handles[dir]; ok {
		h.lastAccess = time.Now()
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

	// One-time migration: copy data from legacy memory.db into minicode.db.
	migrateLegacyMemoryDB(dir, database.DB)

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

	if n, err := h.PlanStore.FailStuckBreakdowns(); err != nil {
		slog.Warn("recover stuck plan breakdowns", "workspace", dir, "err", err)
	} else if n > 0 {
		slog.Info("marked stuck plan breakdowns as failed", "workspace", dir, "count", n)
	}

	if recovered, err := h.Store.RecoverAllStuckMessages(dir); err != nil {
		slog.Warn("recover stuck agent messages", "workspace", dir, "err", err)
	} else if recovered.MessagesAborted > 0 || recovered.ToolsCancelled > 0 {
		slog.Info("recovered stuck agent messages",
			"workspace", dir,
			"messages", recovered.MessagesAborted,
			"tools", recovered.ToolsCancelled,
		)
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if existing, ok := p.handles[dir]; ok {
		_ = database.Close()
		existing.lastAccess = time.Now()
		return existing, nil
	}
	h.lastAccess = time.Now()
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
	mem, err := p.openMem(h.Dir, h.DB)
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
	if p.closed {
		return
	}
	p.closed = true
	close(p.stopCh)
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

// SetIdleTimeout 设置 workspace 不活跃超时时长。设为 0 禁用自动关闭。
func (p *WorkspacePool) SetIdleTimeout(d time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.idleTimeout = d
}

// RetainDir marks a directory as actively used (e.g. running agent loop).
// The idle reaper will not close a retained directory's handle.
// Pairs with ReleaseDir; safe to call multiple times for the same dir.
func (p *WorkspacePool) RetainDir(dir string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.activeDirs[dir]++
}

// ReleaseDir decrements the reference count for a retained directory.
// When the count reaches zero the directory becomes eligible for idle cleanup.
func (p *WorkspacePool) ReleaseDir(dir string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if n := p.activeDirs[dir]; n > 1 {
		p.activeDirs[dir] = n - 1
	} else {
		delete(p.activeDirs, dir)
	}
}

// RefreshDir updates the lastAccess timestamp for a directory,
// keeping it alive against the idle reaper.
func (p *WorkspacePool) RefreshDir(dir string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if h, ok := p.handles[dir]; ok {
		h.lastAccess = time.Now()
	}
}

// idleReaper 定期检查并关闭超过 idleTimeout 未被访问的 workspace 连接。
// 同一个 tick 顺带触发 terminalReaper（若有），回收终端断连超时 session，
// 从而一个周期 goroutine 同时服务 workspace 回收与终端宽限期回收。
func (p *WorkspacePool) idleReaper() {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-p.stopCh:
			return
		case <-ticker.C:
			p.reapIdle()
			if fn := p.getTerminalReaper(); fn != nil {
				fn()
			}
		}
	}
}

// getTerminalReaper returns the configured terminal reaper callback (may be nil).
func (p *WorkspacePool) getTerminalReaper() func() {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.terminalReaper
}

// SetTerminalReaper registers a callback invoked on each idleReaper tick. Pass
// nil to disable. The server wires the terminal Manager's ReapIdle here so its
// disconnect grace reaping reuses the existing periodic ticker.
func (p *WorkspacePool) SetTerminalReaper(fn func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.terminalReaper = fn
}

// reapIdle 关闭所有不活跃超时的 workspace 连接。
func (p *WorkspacePool) reapIdle() {
	p.mu.Lock()
	timeout := p.idleTimeout
	if timeout <= 0 {
		p.mu.Unlock()
		return
	}
	now := time.Now()
	var idleDirs []string
	for dir, h := range p.handles {
		if now.Sub(h.lastAccess) >= timeout && p.activeDirs[dir] == 0 {
			idleDirs = append(idleDirs, dir)
		}
	}
	p.mu.Unlock()

	if len(idleDirs) == 0 {
		return
	}

	// 逐个关闭，避免长时间持有锁
	for _, dir := range idleDirs {
		p.closeOne(dir)
	}
}

// closeOne 关闭并移除指定 workspace 的数据库连接。
func (p *WorkspacePool) closeOne(dir string) {
	p.mu.Lock()
	h, ok := p.handles[dir]
	if !ok || h == nil {
		p.mu.Unlock()
		return
	}
	delete(p.handles, dir)
	p.mu.Unlock()

	h.memMu.Lock()
	if h.mem != nil && h.mem.Store != nil {
		_ = h.mem.Store.Close()
	}
	h.mem = nil
	h.memMu.Unlock()
	if h.DB != nil {
		_ = h.DB.Close()
	}
	slog.Info("workspace closed due to idle timeout", "dir", dir)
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
		reg.Register(tool.NewDocRetrieveTool(h.DocindexStore, docEmbedder, h.NoteStore, h.Semantic))
	}
	reg.Register(tool.NewNotebookTool(h.NoteStore))
	reg.Register(tool.NewNotebookManageTool(h.NoteStore))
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


// migrateLegacyMemoryDB copies data from a legacy memory.db into the shared
// minicode.db. It runs once per workspace: after copying, the old file is
// renamed to memory.db.migrated so it won't be touched again.
func migrateLegacyMemoryDB(workspace string, targetDB *sql.DB) {
	legacyPath := filepath.Join(paths.StateRoot(workspace), "memory.db")
	info, err := os.Stat(legacyPath)
	if err != nil || info == nil {
		return // no legacy file, nothing to do
	}

	slog.Info("migrating legacy memory.db into minicode.db", "workspace", workspace)

	srcDB, err := sql.Open("sqlite", legacyPath+"?_mode=ro&_journal_mode=WAL")
	if err != nil {
		slog.Warn("memory migration: cannot open legacy db", "err", err)
		return
	}
	defer srcDB.Close()

	// Check if the legacy DB has the old "sessions" table (not memory_session).
	var tableCount int
	_ = srcDB.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='sessions'`).Scan(&tableCount)
	if tableCount == 0 {
		// Already migrated or new DB — nothing to do.
		renameLegacyDB(legacyPath)
		return
	}

	tx, err := targetDB.Begin()
	if err != nil {
		slog.Warn("memory migration: begin tx failed", "err", err)
		return
	}
	defer tx.Rollback()

	// Migrate sessions.
	if rows, err := srcDB.Query(`SELECT id, name, created_at, last_accessed_at FROM sessions`); err == nil {
		defer rows.Close()
		for rows.Next() {
			var id, name string
			var createdAt, lastAccessAt int64
			if err := rows.Scan(&id, &name, &createdAt, &lastAccessAt); err != nil {
				continue
			}
			_, _ = tx.Exec(`INSERT OR IGNORE INTO memory_session (id, name, created_at, last_accessed_at) VALUES (?, ?, ?, ?)`,
				id, name, createdAt, lastAccessAt)
		}
	}

	// Migrate nodes.
	if rows, err := srcDB.Query(`SELECT id, session_id, type, key, content, question, response, topic_name, embedding, summary, labels, "order", created_at, accessed_at FROM nodes`); err == nil {
		defer rows.Close()
		for rows.Next() {
			var (
				id                                                      int64
				sessionID, typ, key                                     string
				content, question, response, topicName, summary, labels string
				embedding                                               sql.NullString
				ord                                                     int
				createdAt, accessedAt                                   int64
			)
			if err := rows.Scan(&id, &sessionID, &typ, &key, &content, &question, &response, &topicName, &embedding, &summary, &labels, &ord, &createdAt, &accessedAt); err != nil {
				continue
			}
			var emb any
			if embedding.Valid {
				emb = embedding.String
			}
			_, _ = tx.Exec(`INSERT OR IGNORE INTO memory_node (session_id, type, key, content, question, response, topic_name, embedding, summary, labels, "order", created_at, accessed_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				sessionID, typ, key, content, question, response, topicName, emb, summary, labels, ord, createdAt, accessedAt)
		}
	}

	// Migrate edges.
	if rows, err := srcDB.Query(`SELECT id, session_id, from_key, to_key, rel_type, weight, created_at FROM edges`); err == nil {
		defer rows.Close()
		for rows.Next() {
			var (
				id                                 int64
				sessionID, fromKey, toKey, relType string
				weight                             float64
				createdAt                          int64
			)
			if err := rows.Scan(&id, &sessionID, &fromKey, &toKey, &relType, &weight, &createdAt); err != nil {
				continue
			}
			_, _ = tx.Exec(`INSERT OR IGNORE INTO memory_edge (session_id, from_key, to_key, rel_type, weight, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
				sessionID, fromKey, toKey, relType, weight, createdAt)
		}
	}

	// Migrate memory_collection.
	if rows, err := srcDB.Query(`SELECT id, name, created_at FROM memory_collection`); err == nil {
		defer rows.Close()
		for rows.Next() {
			var id int64
			var name string
			var createdAt int64
			if err := rows.Scan(&id, &name, &createdAt); err != nil {
				continue
			}
			_, _ = tx.Exec(`INSERT OR IGNORE INTO memory_collection (name, created_at) VALUES (?, ?)`, name, createdAt)
		}
	}

	// Migrate memory_document.
	if rows, err := srcDB.Query(`SELECT id, collection, content, embedding, created_at FROM memory_document`); err == nil {
		defer rows.Close()
		for rows.Next() {
			var (
				id                  int64
				collection, content string
				embedding           sql.NullString
				createdAt           int64
			)
			if err := rows.Scan(&id, &collection, &content, &embedding, &createdAt); err != nil {
				continue
			}
			var emb any
			if embedding.Valid {
				emb = embedding.String
			}
			_, _ = tx.Exec(`INSERT OR IGNORE INTO memory_document (collection, content, embedding, created_at) VALUES (?, ?, ?, ?)`,
				collection, content, emb, createdAt)
		}
	}

	if err := tx.Commit(); err != nil {
		slog.Warn("memory migration: commit failed", "err", err)
		return
	}

	slog.Info("memory migration completed", "workspace", workspace)
	renameLegacyDB(legacyPath)
}

func renameLegacyDB(path string) {
	migrated := path + ".migrated"
	if err := os.Rename(path, migrated); err != nil {
		slog.Warn("could not rename legacy memory.db", "path", path, "err", err)
		return
	}
	// Also remove WAL/SHM files if present.
	os.Remove(path + "-wal")
	os.Remove(path + "-shm")
	slog.Info("legacy memory.db renamed", "path", migrated)
}
