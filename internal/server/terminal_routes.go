package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/go-chi/chi/v5"
	"github.com/prasenjeet-symon/minicode/internal/terminal"
)

// heartbeatInterval is how often the server sends a WebSocket ping frame.
// The terminal now follows a lifecycle tied strictly to the browser page:
// when the WebSocket drops the session (and its PTY shell) is torn down
// immediately, so the ping is only used to keep the connection alive through
// proxies while the page is open.
const heartbeatInterval = 30 * time.Second

func (s *Server) handleListTerminalSessions(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(s.terminalMgr.ListSessions())
}

// publishTerminalSessionChange broadcasts a terminal session change event via the
// event bus so that connected front-ends can update their session list immediately
// instead of relying on periodic polling.
func (s *Server) publishTerminalSessionChange() {
	sessions := s.terminalMgr.ListSessions()
	s.bus.Publish("terminal.sessions.updated", map[string]any{
		"sessions": sessions,
	})
}

type createTerminalSessionRequest struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Directory string `json:"directory"`
}

func (s *Server) handleCreateTerminalSession(w http.ResponseWriter, r *http.Request) {
	var req createTerminalSessionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if req.ID == "" {
		http.Error(w, "missing session id", http.StatusBadRequest)
		return
	}
	s.terminalMgr.CreateEntry(req.ID, req.Directory, req.Label)
	s.publishTerminalSessionChange()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(terminal.SessionInfo{
		ID:        req.ID,
		Label:     req.Label,
		Cwd:       req.Directory,
		CreatedAt: float64(time.Now().UnixMilli()),
	})
}

func (s *Server) handleDeleteTerminalSession(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		http.Error(w, "missing session id", http.StatusBadRequest)
		return
	}
	s.terminalMgr.Close(id)
	s.publishTerminalSessionChange()
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleTerminalWS(w http.ResponseWriter, r *http.Request) {
	dir := s.resolveDir(r)
	if err := ValidateDir(dir); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
	})
	if err != nil {
		slog.Warn("terminal websocket accept failed", "err", err)
		return
	}
	defer conn.Close(websocket.StatusNormalClosure, "closed")

	ctx := r.Context()

	// Support reconnecting to an existing session via ?session_id=...
	sessID := r.URL.Query().Get("session_id")
	label := r.URL.Query().Get("label")
	var sess *terminal.Session
	var needsSpawn bool
	if sessID != "" {
		sess, needsSpawn = s.terminalMgr.ReconnectOrCreate(sessID)
		if needsSpawn {
			// Entry-only session — spawn PTY now
			if err := s.terminalMgr.SpawnPTY(sessID, dir, terminal.DefaultCols, terminal.DefaultRows); err != nil {
				_ = conn.Write(ctx, websocket.MessageText, terminal.EncodeError(err.Error()))
				conn.Close(websocket.StatusInternalError, "spawn failed")
				return
			}
			sess = s.terminalMgr.GetSession(sessID)
			// Update label if provided by the client
			if label != "" && sess != nil {
				sess.SetLabel(label)
			}
		}
	}
	if sess == nil {
		// If a specific session_id was requested but not found (e.g. the shell
		// exited and the session was reaped), do NOT silently create a new
		// session. Instead, tell the client the session is gone so it can
		// decide whether to create a fresh one.
		if sessID != "" {
			_ = conn.Write(ctx, websocket.MessageText, terminal.EncodeError("session expired"))
			conn.Close(websocket.StatusNormalClosure, "session expired")
			return
		}
		var createErr error
		sess, createErr = s.terminalMgr.Create(dir, label, terminal.DefaultCols, terminal.DefaultRows)
		if createErr != nil {
			_ = conn.Write(ctx, websocket.MessageText, terminal.EncodeError(createErr.Error()))
			conn.Close(websocket.StatusInternalError, "spawn failed")
			return
		}
	}
	// Publish connected state so front-ends can update immediately.
	s.publishTerminalSessionChange()

	// Send the session ID to the client so it can reconnect later.
	_ = conn.Write(ctx, websocket.MessageText, terminal.EncodeConnected(sess.ID))

	// Register this connection with the session (single active connection).
	cs := sess.AddConnection()

	// Replay buffered output and stream live output from the ring buffer.
	// Each connection has its own readPos and notification channel, so a
	// reconnecting browser resumes where it left off.
	writeDone := make(chan struct{})
	go func() {
		defer close(writeDone)
		readPos := cs.ReadPos()
		slog.Debug("terminal writeDone goroutine started", "id", sess.ID, "connID", cs.ID(), "readPos", readPos)
		wf := func(data []byte) error {
			return conn.Write(ctx, websocket.MessageBinary, data)
		}
		_ = sess.ReplayAndStream(wf, &readPos, cs)
		cs.SetReadPos(readPos) // persist updated readPos for potential future use
		slog.Debug("terminal writeDone goroutine finished", "id", sess.ID, "connID", cs.ID())
	}()

	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		for {
			typ, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			switch typ {
			case websocket.MessageBinary:
				_ = sess.Write(data)
			case websocket.MessageText:
				if msg, err := terminal.ParseResize(data); err == nil && msg.Type == terminal.MsgResize {
					_ = sess.Resize(msg.Cols, msg.Rows)
					continue
				}
			}
		}
	}()

	// Keep the connection alive through proxies. coder/websocket.Ping sends
	// a ping frame and waits for pong via the concurrent Read loop.
	// This is the browser's liveness heartbeat: if the browser closes or the
	// connection drops, the read loop observes the disconnect and the session
	// (with its PTY shell) is closed immediately — no grace window.
	go func() {
		ticker := time.NewTicker(heartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-cs.Done():
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := conn.Ping(ctx); err != nil {
					return
				}
			}
		}
	}()

	// Wait for any of the termination conditions. We watch cs.Done() which is
	// closed by Session.Close() when the session is torn down, plus the context
	// and read/write goroutines.
	select {
	case <-cs.Done():
		// Connection was removed (session closed or all connections torn down).
	case <-ctx.Done():
	case <-writeDone:
	case <-readDone:
	}

	// Send exit notification if the session has ended. Use the session's
	// ExitCodeValue method which is safe for multiple concurrent callers.
	if code, ok := sess.ExitCodeValue(); ok {
		_ = conn.Write(ctx, websocket.MessageText, terminal.EncodeExit(code))
	}

	// Unregister this connection. The terminal's lifecycle is strictly tied to
	// this WebSocket: closing the page or dropping the connection tears the
	// session (and its PTY shell) down immediately. There is no 30s idle-reap
	// grace window and no detach/reconnect persistence — page closed == shell
	// closed.
	sess.RemoveConnection(cs)
	s.terminalMgr.Close(sess.ID)
	s.publishTerminalSessionChange()
}
