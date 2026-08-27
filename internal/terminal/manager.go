package terminal

import (
	"sort"
	"sync"
)

// Manager tracks active terminal sessions.
//
// Every session is created with a live PTY shell and a single WebSocket
// connection. Its lifecycle is strictly tied to that WebSocket: when the
// connection drops, handleTerminalWS closes the session (and its PTY shell)
// immediately. There is no reconnect/detach grace window and no periodic
// reaper — a connected session is always closed by the WS handler.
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

// Create creates a new session with the given id, spawning a PTY shell in
// cwd. The id is caller-supplied (the front-end generates a fresh uuid per
// session) so the server keeps the same id the browser uses.
func (m *Manager) Create(id, cwd, label string, cols, rows uint16) (*Session, error) {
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