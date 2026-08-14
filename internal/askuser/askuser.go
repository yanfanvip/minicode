package askuser

import (
	"fmt"
	"sync"
	"time"
)

const (
	DefaultTimeout = 10 * time.Minute
	MaxOptions     = 5
	CustomOptionID = "__custom__"
)

type Option struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

type Request struct {
	SessionID   string
	CallID      string
	Question    string
	Options     []Option
	Recommended string
	AllowCustom bool
	Timeout     time.Duration
}

type Reply struct {
	OptionID   string `json:"optionId"`
	CustomText string `json:"customText,omitempty"`
	Source     string `json:"source"` // user | timeout | abort
}

type Pending struct {
	Request  Request
	Deadline time.Time
	replyCh  chan Reply
}

type Manager struct {
	mu      sync.Mutex
	pending map[string]*Pending
}

func NewManager() *Manager {
	return &Manager{pending: make(map[string]*Pending)}
}

func key(sessionID, callID string) string {
	return sessionID + "\x00" + callID
}

// Begin registers a pending ask and returns the Pending handle.
func (m *Manager) Begin(req Request) (*Pending, error) {
	if req.SessionID == "" || req.CallID == "" {
		return nil, fmt.Errorf("sessionId and callId required")
	}
	if req.Timeout <= 0 {
		req.Timeout = DefaultTimeout
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	k := key(req.SessionID, req.CallID)
	if _, exists := m.pending[k]; exists {
		return nil, fmt.Errorf("ask_user already pending for this call")
	}
	p := &Pending{
		Request:  req,
		Deadline: time.Now().Add(req.Timeout),
		replyCh:  make(chan Reply, 1),
	}
	m.pending[k] = p
	return p, nil
}

// Get returns a pending request snapshot for UI/API.
func (m *Manager) Get(sessionID, callID string) (*Pending, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.pending[key(sessionID, callID)]
	return p, ok
}

// GetSolePending returns the only pending ask for a session, if exactly one exists.
// Used when the client omits callId (or part.callId was empty).
func (m *Manager) GetSolePending(sessionID string) (*Pending, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var found *Pending
	for _, p := range m.pending {
		if p.Request.SessionID != sessionID {
			continue
		}
		if found != nil {
			return nil, false
		}
		found = p
	}
	if found == nil {
		return nil, false
	}
	return found, true
}

// Reply delivers a user response. Returns false if nothing pending.
func (m *Manager) Reply(sessionID, callID string, reply Reply) bool {
	m.mu.Lock()
	p, ok := m.pending[key(sessionID, callID)]
	if !ok {
		m.mu.Unlock()
		return false
	}
	delete(m.pending, key(sessionID, callID))
	m.mu.Unlock()
	if reply.Source == "" {
		reply.Source = "user"
	}
	select {
	case p.replyCh <- reply:
	default:
	}
	return true
}

// Cancel removes a pending ask (e.g. abort). Waiters get Source=abort.
func (m *Manager) Cancel(sessionID, callID string) {
	m.Reply(sessionID, callID, Reply{Source: "abort"})
}

// CancelSession cancels all pending asks for a session.
func (m *Manager) CancelSession(sessionID string) {
	m.mu.Lock()
	var keys []string
	for k, p := range m.pending {
		if p.Request.SessionID == sessionID {
			keys = append(keys, k)
		}
	}
	for _, k := range keys {
		p := m.pending[k]
		delete(m.pending, k)
		select {
		case p.replyCh <- Reply{Source: "abort"}:
		default:
		}
	}
	m.mu.Unlock()
}

// Wait blocks until user reply, timeout (recommended), or ctx cancel.
func (m *Manager) Wait(ctxDone <-chan struct{}, p *Pending) Reply {
	timeout := time.Until(p.Deadline)
	if timeout < 0 {
		timeout = 0
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case reply := <-p.replyCh:
		m.cleanup(p)
		return reply
	case <-timer.C:
		m.cleanup(p)
		return Reply{
			OptionID: p.Request.Recommended,
			Source:   "timeout",
		}
	case <-ctxDone:
		m.cleanup(p)
		// 如果此时已经超时，返回 timeout 而非 abort
		// 这样超时时会自动选择推荐项
		if time.Now().After(p.Deadline) {
			return Reply{
				OptionID: p.Request.Recommended,
				Source:   "timeout",
			}
		}
		return Reply{Source: "abort"}
	}
}

func (m *Manager) cleanup(p *Pending) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.pending, key(p.Request.SessionID, p.Request.CallID))
}
