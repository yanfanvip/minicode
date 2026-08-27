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
// The terminal follows a lifecycle tied strictly to the browser page: when
// the WebSocket drops the session (and its PTY shell) is torn down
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

	// The front-end generates a fresh session id per session and passes it here
	// so the server creates a session carrying the same id the browser uses for
	// bookkeeping. There is no reconnection: every WS attach spawns a brand-new
	// session and PTY shell. The id is never looked up or reused.
	sessID := r.URL.Query().Get("id")
	if sessID == "" {
		_ = conn.Write(ctx, websocket.MessageText, terminal.EncodeError("missing session id"))
		conn.Close(websocket.StatusInternalError, "missing id")
		return
	}
	label := r.URL.Query().Get("label")
	sess, createErr := s.terminalMgr.Create(sessID, dir, label, terminal.DefaultCols, terminal.DefaultRows)
	if createErr != nil {
		_ = conn.Write(ctx, websocket.MessageText, terminal.EncodeError(createErr.Error()))
		conn.Close(websocket.StatusInternalError, "spawn failed")
		return
	}
	// Publish connected state so front-ends can update immediately.
	s.publishTerminalSessionChange()

	_ = conn.Write(ctx, websocket.MessageText, terminal.EncodeConnected(sess.ID))

	// Register this connection with the session (single active connection).
	// PTY output is forwarded straight to the WebSocket by the session's
	// readLoop via this callback.
	cs := sess.AddConnection(func(data []byte) error {
		return conn.Write(ctx, websocket.MessageBinary, data)
	})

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
	// and read goroutine.
	select {
	case <-cs.Done():
		// Connection was removed (session closed or torn down).
	case <-ctx.Done():
	case <-readDone:
	}

	// Send exit notification if the session has ended. Use the session's
	// ExitCodeValue method which is safe for multiple concurrent callers.
	if code, ok := sess.ExitCodeValue(); ok {
		_ = conn.Write(ctx, websocket.MessageText, terminal.EncodeExit(code))
	}

	// Unregister this connection. The terminal's lifecycle is strictly tied to
	// this WebSocket: closing the page or dropping the connection tears the
	// session (and its PTY shell) down immediately. Page closed == shell closed.
	sess.RemoveConnection(cs)
	s.terminalMgr.Close(sess.ID)
	s.publishTerminalSessionChange()
}