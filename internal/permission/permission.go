package permission

import (
	"log/slog"
	"sync"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/id"
)

type PermissionID = id.PermissionID

type Action string

const (
	Allow Action = "allow"
	Deny  Action = "deny"
	Ask   Action = "ask"
)

type Rule struct {
	Permission string `json:"permission"` // tool name or "edit", "*"
	Pattern    string `json:"pattern"`    // glob pattern
	Action     Action `json:"action"`
}

type Request struct {
	ID        PermissionID
	SessionID string
	Tool      string
	Input     string
	Patterns  []string
}

// PendingRequest holds a permission request awaiting user reply.
type PendingRequest struct {
	Request Request
	ReplyCh chan string // "once", "always", "reject"
}

// Manager manages pending permission requests with automatic timeout cleanup.
type Manager struct {
	mu      sync.Mutex
	pending map[PermissionID]*PendingRequest
}

// PendingTimeout is how long a permission request survives without a reply
// before it is automatically expired. This prevents leaks when users
// disconnect or abandon a request without responding.
const PendingTimeout = 5 * time.Minute

func NewManager() *Manager {
	return &Manager{pending: make(map[PermissionID]*PendingRequest)}
}

// Create registers a new pending request and schedules automatic expiry.
func (m *Manager) Create(req Request) *PendingRequest {
	pr := &PendingRequest{
		Request: req,
		ReplyCh: make(chan string, 1),
	}
	m.mu.Lock()
	m.pending[req.ID] = pr
	m.mu.Unlock()

	// Auto-expire: if nobody replies within PendingTimeout, remove the request
	// and close the channel so the waiter can fall back to reject.
	go func() {
		time.Sleep(PendingTimeout)
		m.mu.Lock()
		defer m.mu.Unlock()
		if _, ok := m.pending[req.ID]; ok {
			delete(m.pending, req.ID)
			close(pr.ReplyCh)
			slog.Warn("permission request timed out", "id", req.ID, "tool", req.Tool, "session", req.SessionID)
		}
	}()

	return pr
}

func (m *Manager) Get(id PermissionID) *PendingRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pending[id]
}

func (m *Manager) Reply(id PermissionID, response string) bool {
	m.mu.Lock()
	pr, ok := m.pending[id]
	if !ok {
		m.mu.Unlock()
		return false
	}
	delete(m.pending, id)
	m.mu.Unlock()

	pr.ReplyCh <- response
	return true
}

// Cancel removes a pending request without sending a reply.
// The Waiter will see a closed channel (zero value) and should treat it as
// a rejected/expired request.
func (m *Manager) Cancel(id PermissionID) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	pr, ok := m.pending[id]
	if !ok {
		return false
	}
	delete(m.pending, id)
	close(pr.ReplyCh)
	return true
}

// CancelSession removes all pending requests for a given session.
func (m *Manager) CancelSession(sessionID string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for id, pr := range m.pending {
		if pr.Request.SessionID == sessionID {
			delete(m.pending, id)
			close(pr.ReplyCh)
			n++
		}
	}
	return n
}
