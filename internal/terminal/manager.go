package terminal

import (
	"log/slog"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"
)

// IdleTimeout is the maximum duration a terminal session can remain idle
// (no user input) before it is automatically closed. This prevents leaked
// sessions from accumulating when clients disconnect unexpectedly.
const IdleTimeout = 5 * time.Minute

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
		if sess.IsIdle(IdleTimeout) {
			idle = append(idle, sess)
		}
	}
	m.mu.Unlock()

	for _, sess := range idle {
		slog.Info("closing idle terminal session", "id", sess.ID, "idle_timeout", IdleTimeout)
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
