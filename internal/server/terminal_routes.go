package server

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/prasenjeet-symon/minicode/internal/terminal"
)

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
	sess, err := s.terminalMgr.Create(dir, terminal.DefaultCols, terminal.DefaultRows)
	if err != nil {
		_ = conn.Write(ctx, websocket.MessageText, terminal.EncodeError(err.Error()))
		conn.Close(websocket.StatusInternalError, "spawn failed")
		return
	}
	defer s.terminalMgr.Close(sess.ID)

	writeDone := make(chan struct{})
	go func() {
		defer close(writeDone)
		for data := range sess.Output {
			if err := conn.Write(ctx, websocket.MessageBinary, data); err != nil {
				return
			}
		}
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
				msg, err := terminal.ParseResize(data)
				if err == nil && msg.Type == terminal.MsgResize {
					_ = sess.Resize(msg.Cols, msg.Rows)
				}
			}
		}
	}()

	// Start a ping goroutine to keep the connection alive through proxies.
	// coder/websocket.Ping sends a ping frame and waits for pong via the
	// concurrent Read loop, so this must run alongside the readDone loop.
	pingDone := make(chan struct{})
	go func() {
		defer close(pingDone)
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-pingDone:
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
	defer func() { close(pingDone) }()

	select {
	case code := <-sess.ExitCode:
		_ = conn.Write(ctx, websocket.MessageText, terminal.EncodeExit(code))
	case <-ctx.Done():
	case <-writeDone:
	case <-readDone:
	}
}
