package terminal

import (
	"log/slog"
	"sync"
	"time"
)

// IdleGracePeriod is how long a disconnected session (PTY shell) survives
// after its WebSocket drops before the periodic reaper closes it. It must be
// comfortably larger than the reaper's tick granularity (1 minute) so a
// transient disconnect followed by a same-id reconnect keeps the shell alive.
const IdleGracePeriod = 90 * time.Second

// Manager tracks active terminal sessions.
//
// Sessions survive their WebSocket dropping: on disconnect they linger for
// IdleGracePeriod so the browser can reconnect with the same id. Reaping is
// NOT done by a dedicated timer here — it reuses the WorkspacePool's existing
// idleReaper tick via ReapIdle, which the server invokes on each tick.
type Manager struct {
	mu       sync.Mutex
	sessions map[string]*Session
}

func NewManager() *Manager {
	m := &Manager{
		sessions: make(map[string]*Session),
	}
	return m
}

// Create returns the session carrying id, reusing a still-alive one on a
// reconnect, or spawning a fresh PTY shell otherwise. The id is
// caller-supplied (the front-end generates a uuid per session) so the server
// keeps the same id the browser uses for bookkeeping.
func (m *Manager) Create(id, cwd, label string, cols, rows uint16) (*Session, error) {
	m.mu.Lock()
	if _, ok := m.sessions[id]; ok {
		sess := m.sessions[id]
		sess.mu.Lock()
		alive := !sess.closed
		sess.mu.Unlock()
		if alive {
			m.mu.Unlock()
			slog.Info("terminal session reused on reconnect", "id", id)
			return sess, nil
		}
	}
	m.mu.Unlock()

	sess, err := newSession(id, cwd, label, cols, rows)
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

// ReapIdle closes every session that has been disconnected for at least grace.
// It is meant to be called from an existing periodic ticker (the workspace
// idleReaper), so no dedicated timer is created here. Connected sessions are
// never reaped.
func (m *Manager) ReapIdle(grace time.Duration) {
	m.mu.Lock()
	now := time.Now()
	var stale []*Session
	for _, sess := range m.sessions {
		sess.mu.Lock()
		disconnected := !sess.Connected && !sess.DisconnectedAt.IsZero() &&
			now.Sub(sess.DisconnectedAt) >= grace
		sess.mu.Unlock()
		if disconnected {
			stale = append(stale, sess)
		}
	}
	m.mu.Unlock()

	for _, sess := range stale {
		// Re-check under the session lock right before closing to avoid killing a
		// session that reconnected (via Manager.Create) while we were collecting
		// the stale list — the grace scan is seconds apart from this close.
		sess.mu.Lock()
		stillDisconnected := !sess.closed && !sess.Connected
		sess.mu.Unlock()
		if !stillDisconnected {
			slog.Info("skipping reconnected terminal session", "id", sess.ID)
			continue
		}
		slog.Info("closing idle terminal session", "id", sess.ID)
		m.Close(sess.ID)
	}
}

func (m *Manager) CloseAll() {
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
