package terminal

import (
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"
)

// DisconnectedIdleTimeout is the grace period after the browser's WebSocket
// disconnects before the session is reaped. The browser heartbeat is 30s and
// the ReplayAndStream/auto-reconnect path re-uploads the same session_id on
// network blips or page refresh, so a short window gives reconnects time to
// win the race. Beyond this window the session is treated as abandoned by the
// browser and killed. Connected sessions are never reaped.
const DisconnectedIdleTimeout = 30 * time.Second

// Manager tracks active terminal sessions.
//
// Idle reaping is event-driven rather than periodic: each session arms a
// one-shot DisconnectedIdleTimeout timer when it becomes disconnected (or when
// created without a connection yet), and cancels it upon reconnect. This gives
// a precise 30s grace window starting from the disconnect moment instead of a
// coarse 1-minute tick, and removes the dedicated reaper goroutine.
type Manager struct {
	mu         sync.Mutex
	sessions   map[string]*Session
	reapTimers map[string]*time.Timer
}

func NewManager() *Manager {
	m := &Manager{
		sessions:   make(map[string]*Session),
		reapTimers: make(map[string]*time.Timer),
	}
	return m
}

// scheduleReap arms a one-shot timer that closes sess after delay if it is
// still disconnected. Connecting (or Close) cancels it via cancelReap.
func (m *Manager) scheduleReap(sess *Session, delay time.Duration) {
	m.mu.Lock()
	m.cancelReapLocked(sess.ID)
	timer := time.AfterFunc(delay, func() {
		// Re-check Connected under the session lock before closing to avoid
		// killing a session that reconnected while the timer was pending.
		sess.mu.Lock()
		connected := sess.Connected
		sess.mu.Unlock()
		if connected {
			slog.Info("skipping recently-reconnected terminal session", "id", sess.ID)
			return
		}
		slog.Info("closing idle terminal session", "id", sess.ID)
		m.Close(sess.ID)
	})
	m.reapTimers[sess.ID] = timer
	m.mu.Unlock()
}

// cancelReap stops any pending idle-reap timer for the session.
func (m *Manager) cancelReap(id string) {
	m.mu.Lock()
	m.cancelReapLocked(id)
	m.mu.Unlock()
}

// cancelReapLocked requires m.mu to be held.
func (m *Manager) cancelReapLocked(id string) {
	if t, ok := m.reapTimers[id]; ok {
		t.Stop()
		delete(m.reapTimers, id)
	}
}

// ScheduleIdleReap arms the disconnect grace timer for sess. It must be called
// after a connection is removed (RemoveConnection). If the session is already
// connected or no longer tracked (e.g. it auto-closed when its shell exited),
// no timer is armed so no goroutine is leaked.
func (m *Manager) ScheduleIdleReap(sess *Session) {
	m.mu.Lock()
	_, tracked := m.sessions[sess.ID]
	m.mu.Unlock()
	if !tracked {
		return
	}
	sess.mu.Lock()
	connected := sess.Connected
	sess.mu.Unlock()
	if connected {
		return
	}
	m.scheduleReap(sess, DisconnectedIdleTimeout)
}

func (m *Manager) Create(cwd, label string, cols, rows uint16) (*Session, error) {
	id := ulid.Make().String()
	sess, err := newSession(id, cwd, label, cols, rows)
	if err != nil {
		return nil, err
	}
	sess.Label = label
	m.mu.Lock()
	m.sessions[id] = sess
	m.mu.Unlock()
	m.cancelReap(id)                              // fresh session has no pending reap yet
	m.scheduleReap(sess, DisconnectedIdleTimeout) // arm idle reap until connected
	return sess, nil
}

// CreateEntry creates a session entry without spawning a PTY process.
// The WebSocket handler later attaches and spawns the PTY via
// ReconnectOrCreate + SpawnPTY.
func (m *Manager) CreateEntry(id, cwd, label string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	sess := &Session{
		ID:             id,
		Label:          label,
		Cwd:            cwd,
		CreatedAt:      now,
		Connected:      false,
		DisconnectedAt: now, // Prevent the idle reap from immediately removing entry-only sessions
		conn:           nil,
		closedCh:       make(chan struct{}),
	}
	m.sessions[id] = sess
	// Entry-only sessions never connect until the browser attaches with the
	// session_id; arm a reap so abandoned entries are cleaned up.
	m.cancelReapLocked(id)
	m.reapTimers[id] = time.AfterFunc(DisconnectedIdleTimeout, func() { m.Close(id) })
}

func (m *Manager) Close(id string) {
	m.cancelReap(id)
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

// ReconnectOrCreate re-associates a session if it exists and is disconnected,
// or returns nil if the session needs a new PTY spawn. If the session exists
// as an entry-only (no PTY), it returns the session with NeedsSpawn=true.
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
	// Session exists but has no PTY (entry-only created via CreateEntry)
	if s.ptmx == nil {
		s.Connected = true
		s.DisconnectedAt = time.Time{}
		m.cancelReap(id)
		return s, true
	}
	// Normal reconnect. The actual (single) connection is registered later via
	// AddConnection; here we just mark the session as re-connected.
	s.Connected = true
	s.DisconnectedAt = time.Time{}
	m.cancelReap(id)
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
	ptmx, proc, platform, err := startPTY(cwd, s.Label, cols, rows)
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
	m.mu.Lock()
	for id, t := range m.reapTimers {
		t.Stop()
		delete(m.reapTimers, id)
	}
	ids := make([]string, 0, len(m.sessions))
	for id := range m.sessions {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	for _, id := range ids {
		m.Close(id)
	}
}
