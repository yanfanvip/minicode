package server

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/go-chi/chi/v5"
	"github.com/prasenjeet-symon/minicode/internal/terminal"
)

// heartbeatInterval is how often the server sends a WebSocket ping frame.
// On a dropped connection the session (with its PTY shell) survives for a
// grace period (see terminal.IdleGracePeriod) so the browser can reconnect
// with the same id; the ping keeps the connection alive through proxies while
// the page is open.
const heartbeatInterval = 30 * time.Second

func (s *Server) handleDeleteTerminalSession(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		http.Error(w, "missing session id", http.StatusBadRequest)
		return
	}
	s.terminalMgr.Close(id)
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

	// The front-end generates a unique id per session and passes it here. On a
	// transient disconnect (reconnect) the manager reuses the still-alive
	// session; otherwise it spawns a fresh session and PTY carrying this id.
	// See Manager.Create for the reuse path.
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
	// The browser's `connected` state is driven locally by onConnect/onClose,
	// so no server-side session-list broadcast is emitted.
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
	// is left disconnected for a grace period (reaped later, not immediately).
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
					// Ping failure means the connection is dead. Close it
					// so the handler select unblocks and the session enters
					// the grace period (instead of lingering as a half-open
					// connection that can never recover).
					conn.Close(websocket.StatusNormalClosure, "ping failed")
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

	// Unregister this connection. The session (and its PTY shell) is NOT torn
	// down here: it lingers for terminal.IdleGracePeriod so the browser can
	// reconnect with the same id on a transient blip. The periodic reaper
	// (hooked into the workspace idleReaper) closes it once abandoned; Delete
	// via handleDeleteTerminalSession closes it explicitly. If the shell itself
	// exited, waitLoop already closed the session and the manager's Create will
	// spawn a fresh one on the next connect.
	sess.RemoveConnection(cs)
}
