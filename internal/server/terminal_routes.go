package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/go-chi/chi/v5"
	"github.com/prasenjeet-symon/minicode/internal/terminal"
)

// heartbeatInterval is how often the server sends a WebSocket ping frame
// to keep the connection alive through proxies.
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

	// NOTE: Disconnect is NOT done in a defer here. It is handled at the end
	// of the function, after the select, so we can distinguish between a normal
	// disconnect and an eviction by a newer connection.

	// Send the session ID to the client so it can reconnect later.
	_ = conn.Write(ctx, websocket.MessageText, terminal.EncodeConnected(sess.ID))

	// Capture the connection version so this handler can detect if a new
	// connection takes over the session.
	connVer, connDone := sess.ConnInfo()

	evicted := false // true if a new connection evicts this one

	// Replay buffered output and stream live output from the ring buffer.
	// This replaces the old Output channel loop and ensures the user sees
	// recent history when reconnecting after a page refresh.
	writeDone := make(chan struct{})
	go func() {
		defer close(writeDone)
		// Use OldestBufferedSeq instead of ConsumeOutput so that all
		// buffered output (including the initial shell prompt) is
		// replayed. ConsumeOutput would return outputSeq, marking
		// everything as already read and causing initial output to be
		// silently dropped.
		readPos := sess.OldestBufferedSeq()
		slog.Debug("terminal writeDone goroutine started", "id", sess.ID, "readPos", readPos)
		wf := func(data []byte) error {
			// Check if this connection has been evicted by a new one.
			select {
			case <-connDone:
				return io.ErrClosedPipe
			default:
			}
			return conn.Write(ctx, websocket.MessageBinary, data)
		}
		_ = sess.ReplayAndStream(wf, &readPos, connDone)
		slog.Debug("terminal writeDone goroutine finished", "id", sess.ID)
	}()

	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		for {
			// Use a deadline-based read so we can periodically check for eviction.
			// The coder/websocket library does not expose a raw deadline-based
			// Read, so we rely on conn.Close() being called when evicted.
			// Instead, we select on connDone via a helper goroutine.
			typ, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			switch typ {
			case websocket.MessageBinary:
				_ = sess.Write(data)
			case websocket.MessageText:
				// Try message types in order of expected frequency.
				if msg, err := terminal.ParseResize(data); err == nil && msg.Type == terminal.MsgResize {
					_ = sess.Resize(msg.Cols, msg.Rows)
					continue
				}
				if msg, err := terminal.ParsePing(data); err == nil && msg.Type == terminal.MsgPing {
					// Refresh idle timeout so the session stays alive even
					// when the user is merely reading output.
					sess.Touch()
					_ = conn.Write(ctx, websocket.MessageText, terminal.EncodePong())
					continue
				}
			}
		}
	}()

	// When a new connection takes over, mark evicted so the main select
	// exits. The deferred conn.Close will clean up the WebSocket.
	go func() {
		select {
		case <-connDone:
			evicted = true
		case <-ctx.Done():
		}
	}()

	// Keep the connection alive through proxies. coder/websocket.Ping sends
	// a ping frame and waits for pong via the concurrent Read loop.
	// Also, the application-level ping from the client updates LastActive
	// to prevent idle timeout.
	go func() {
		ticker := time.NewTicker(heartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-connDone:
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
	select {
	case code := <-sess.ExitCode:
		_ = conn.Write(ctx, websocket.MessageText, terminal.EncodeExit(code))
	case <-connDone:
		// A new connection took over. Only disconnect if we are still the
		// current version (race: close and new connect happening together).
		curVer, _ := sess.ConnInfo()
		if curVer != connVer {
			evicted = true
		}
	case <-ctx.Done():
	case <-writeDone:
	case <-readDone:
	}

	// Only mark disconnected if this connection was NOT evicted by a newer one.
	// If evicted, the new connection already set Connected=true.
	if !evicted {
		s.terminalMgr.Disconnect(sess.ID)
	}
	s.publishTerminalSessionChange()
}
