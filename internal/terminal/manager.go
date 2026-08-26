package terminal

import (
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"
)

// DisconnectedIdleTimeout is the grace period after ALL clients disconnect
// before the session is reaped. This allows the user to reconnect and
// resume the existing session. Connected sessions are never reaped.
const DisconnectedIdleTimeout = 5 * time.Minute

// cleanupInterval is how often the reaper goroutine checks for idle sessions.
const cleanupInterval = 1 * time.Minute

// Manager tracks active terminal sessions.
type Manager struct {
	mu       sync.Mutex
	sessions map[string]*Session
	stopCh   chan struct{}
}

func NewManager() *Manager {
	m := &Manager{
		sessions: make(map[string]*Session),
		stopCh:   make(chan struct{}),
	}
	go m.reaper()
	return m
}

// reaper periodically closes sessions that have been idle beyond IdleTimeout.
func (m *Manager) reaper() {
	ticker := time.NewTicker(cleanupInterval)
	defer ticker.Stop()
	for {
		select {
		case <-m.stopCh:
			return
		case <-ticker.C:
			m.closeIdleSessions()
		}
	}
}

func (m *Manager) closeIdleSessions() {
	m.mu.Lock()
	var idle []*Session
	for _, sess := range m.sessions {
		if sess.IsIdle(DisconnectedIdleTimeout) {
			idle = append(idle, sess)
		}
	}
	m.mu.Unlock()

	for _, sess := range idle {
		// Re-check Connected under the session lock to avoid killing a session
		// that reconnected between collecting the idle list and calling Close.
		sess.mu.Lock()
		connected := sess.Connected
		sess.mu.Unlock()
		if connected {
			slog.Info("skipping recently-reconnected terminal session", "id", sess.ID)
			continue
		}
		slog.Info("closing idle terminal session", "id", sess.ID, "connected", connected)
		m.Close(sess.ID)
	}
}

func (m *Manager) Create(cwd, label string, cols, rows uint16) (*Session, error) {
	id := ulid.Make().String()
	sess, err := newSession(id, cwd, cols, rows)
	if err != nil {
		return nil, err
	}
	sess.Label = label
	m.mu.Lock()
	m.sessions[id] = sess
	m.mu.Unlock()
	return sess, nil
}

// CreateEntry creates a session entry without spawning a PTY process.
// The actual WebSocket connection will be established later via Reconnect.
func (m *Manager) CreateEntry(id, cwd, label string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	sess := &Session{
		ID:           id,
		Label:        label,
		Cwd:          cwd,
		CreatedAt:    now,
		Connected:    false,
		DisconnectedAt: now, // Prevent reaper from immediately removing entry-only sessions
	}
	m.sessions[id] = sess
}

func (m *Manager) Close(id string) {
	m.mu.Lock()
	sess, ok := m.sessions[id]
	if ok {
		delete(m.sessions, id)
	}
	m.mu.Unlock()
	if ok && sess != nil {
		sess.Close()
	}
}

// Disconnect marks a session as disconnected (WebSocket gone) but keeps it
// alive for potential reconnection within the disconnected grace period.
func (m *Manager) Disconnect(id string) {
	m.mu.Lock()
	sess, ok := m.sessions[id]
	m.mu.Unlock()
	if ok && sess != nil {
		sess.Disconnect()
		slog.Info("terminal session disconnected", "id", id)
	}
}

// Reconnect re-associates a disconnected session and refreshes its activity
// timer. Returns the session if found and still alive, or nil.
// For sessions created via CreateEntry (no PTY), this marks them connected;
// the actual PTY spawn happens at the WebSocket handler level.
func (m *Manager) Reconnect(id string) *Session {
	m.mu.Lock()
	sess, ok := m.sessions[id]
	m.mu.Unlock()
	if !ok || sess == nil {
		return nil
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if sess.closed || sess.Connected {
		return nil
	}
	sess.Connected = true
	sess.LastActive = time.Now()
	sess.DisconnectedAt = time.Time{}
	slog.Info("terminal session reconnected", "id", id)
	return sess
}

// ReconnectOrCreate re-associates a session if it exists and is disconnected,
// or returns nil if the session needs a new PTY spawn. If the session exists
// as an entry-only (no PTY), it returns the session with NeedsSpawn=true.
// If the session exists but is already connected to another client, the old
// connection is evicted (version bump) and the new connection takes over,
// returning the session with needsSpawn=false.
func (m *Manager) ReconnectOrCreate(id string) (sess *Session, needsSpawn bool) {
	m.mu.Lock()
	s, ok := m.sessions[id]
	m.mu.Unlock()
	if !ok || s == nil {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, false
	}
	if s.Connected {
		// Evict the old connection by bumping the version and signaling it
		// to stop. The new handler will take over.
		s.connVersion++
		if s.connDone != nil {
			close(s.connDone)
		}
		s.connDone = make(chan struct{})
		slog.Info("terminal session evicted old connection for reconnect", "id", id)
	}
	// Session exists but has no PTY (entry-only created via CreateEntry)
	if s.ptmx == nil {
		s.Connected = true
		s.LastActive = time.Now()
		s.DisconnectedAt = time.Time{}
		return s, true
	}
	// Normal reconnect
	s.Connected = true
	s.LastActive = time.Now()
	s.DisconnectedAt = time.Time{}
	if s.connDone == nil {
		s.connDone = make(chan struct{})
	}
	slog.Info("terminal session reconnected", "id", id)
	return s, false
}

// SpawnPTY initializes the PTY for an entry-only session.
func (m *Manager) SpawnPTY(id, cwd string, cols, rows uint16) error {
	m.mu.Lock()
	sess, ok := m.sessions[id]
	m.mu.Unlock()
	if !ok || sess == nil {
		return nil
	}
	return sess.spawnPTY(cwd, cols, rows)
}

// spawnPTY initializes the PTY for a session that was created as an entry.
func (s *Session) spawnPTY(cwd string, cols, rows uint16) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cols == 0 {
		cols = DefaultCols
	}
	if rows == 0 {
		rows = DefaultRows
	}
	ptmx, proc, platform, err := startPTY(cwd, cols, rows)
	if err != nil {
		return err
	}
	s.ptmx = ptmx
	s.proc = proc
	s.platform = platform
	s.Cwd = cwd
	// Initialize ring buffer if not already allocated (entry-only sessions
	// created via CreateEntry do not have outputBuf).
	if s.outputBuf == nil {
		s.outputBuf = make([][]byte, outputBufSize)
	}
	if s.outputNotify == nil {
		s.outputNotify = make(chan struct{}, 1)
	}
	go s.readLoop()
	go s.waitLoop()
	return nil
}

// GetSession returns the session with the given ID, or nil.
func (m *Manager) GetSession(id string) *Session {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sessions[id]
}

// SessionInfo is a lightweight snapshot of a session for listing.
type SessionInfo struct {
	ID        string  `json:"id"`
	Label     string  `json:"label"`
	Connected bool    `json:"connected"`
	Cwd       string  `json:"cwd"`
	CreatedAt float64 `json:"createdAt"`
}

// ListSessions returns info about all active sessions, ordered by creation time.
func (m *Manager) ListSessions() []SessionInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	infos := make([]SessionInfo, 0, len(m.sessions))
	for _, sess := range m.sessions {
		sess.mu.Lock()
		infos = append(infos, SessionInfo{
			ID:        sess.ID,
			Label:     sess.Label,
			Connected: sess.Connected,
			Cwd:       sess.Cwd,
			CreatedAt: float64(sess.CreatedAt.UnixMilli()),
		})
		sess.mu.Unlock()
	}
	sort.Slice(infos, func(i, j int) bool {
		return infos[i].CreatedAt < infos[j].CreatedAt
	})
	return infos
}

func (m *Manager) CloseAll() {
	close(m.stopCh)
	m.mu.Lock()
	ids := make([]string, 0, len(m.sessions))
	for id := range m.sessions {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	for _, id := range ids {
		m.Close(id)
	}
}
