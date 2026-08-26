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
		slog.Info("closing idle terminal session", "id", sess.ID, "connected", sess.Connected)
		m.Close(sess.ID)
	}
}

func (m *Manager) Create(cwd string, cols, rows uint16) (*Session, error) {
	id := ulid.Make().String()
	sess, err := newSession(id, cwd, cols, rows)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.sessions[id] = sess
	m.mu.Unlock()
	return sess, nil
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

// GetSession returns the session with the given ID, or nil.
func (m *Manager) GetSession(id string) *Session {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sessions[id]
}

// SessionInfo is a lightweight snapshot of a session for listing.
type SessionInfo struct {
	ID        string `json:"id"`
	Connected bool   `json:"connected"`
	Cwd       string `json:"cwd"`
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
			Connected: sess.Connected,
			Cwd:       sess.Cwd,
		})
		sess.mu.Unlock()
	}
	sort.Slice(infos, func(i, j int) bool {
		return infos[i].ID < infos[j].ID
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
