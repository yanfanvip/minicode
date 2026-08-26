package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/prasenjeet-symon/minicode/internal/bus"
)

func (s *Server) handleEvent(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming not supported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no") // disable nginx buffering if present

	// Tell the browser to reconnect after 200 ms if the connection drops.
	// This replaces the client-side exponential backoff and keeps the session
	// always listening without long gaps.
	fmt.Fprintf(w, "retry: 200\n\n")
	flusher.Flush()

	connected, _ := json.Marshal(map[string]any{"type": "server.connected"})
	fmt.Fprintf(w, "data: %s\n\n", connected)
	flusher.Flush()

	// Send initial config so clients know memory status etc. without polling.
	cfgPayload := s.configPayload()
	configData, _ := json.Marshal(map[string]any{
		"type":       "server.config",
		"properties": cfgPayload,
	})
	fmt.Fprintf(w, "data: %s\n\n", configData)
	flusher.Flush()

	ch := s.bus.SubscribeAll()
	defer s.bus.Unsubscribe(ch)

	heartbeat := time.NewTicker(5 * time.Second)
	defer heartbeat.Stop()

	done := r.Context().Done()

	for {
		select {
		case <-done:
			return
		case evt, ok := <-ch:
			if !ok {
				return
			}
			data, err := json.Marshal(evt)
			if err != nil {
				slog.Error("marshal event", "err", err)
				continue
			}
			fmt.Fprintf(w, "data: %s\n\n", data)
			flusher.Flush()
		case <-heartbeat.C:
			hb, _ := json.Marshal(map[string]any{"type": "server.heartbeat"})
			fmt.Fprintf(w, "data: %s\n\n", hb)
			flusher.Flush()
		}
	}
}

// handleEventWS mirrors /api/event over WebSocket for clients where SSE is unreliable.
func (s *Server) handleEventWS(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
	})
	if err != nil {
		slog.Warn("event websocket accept failed", "err", err)
		return
	}
	defer conn.Close(websocket.StatusNormalClosure, "closed")

	ctx := r.Context()
	writeJSON := func(v any) error {
		data, err := json.Marshal(v)
		if err != nil {
			return err
		}
		return conn.Write(ctx, websocket.MessageText, data)
	}

	if err := writeJSON(map[string]any{"type": "server.connected"}); err != nil {
		return
	}
	if err := writeJSON(map[string]any{
		"type":       "server.config",
		"properties": s.configPayload(),
	}); err != nil {
		return
	}

	ch := s.bus.SubscribeAll()
	defer s.bus.Unsubscribe(ch)

	// Read loop: discard client frames so half-close and protocol-level pongs
	// are handled. This also lets conn.Ping wait for pong.
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		for {
			if _, _, err := conn.Read(ctx); err != nil {
				return
			}
		}
	}()

	// Keep the connection alive through proxies using a protocol-level ping
	// frame (like the terminal WebSocket) instead of a separate application
	// heartbeat. The pong is received by the read loop above, so a dropped or
	// half-closed connection surfaces via readDone. The period matches the
	// terminal heartbeat interval.
	pingDone := make(chan struct{})
	defer close(pingDone)
	go func() {
		ticker := time.NewTicker(heartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-readDone:
				return
			case <-pingDone:
				return
			case <-ticker.C:
				if err := conn.Ping(ctx); err != nil {
					return
				}
			}
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return
		case <-readDone:
			return
		case evt, ok := <-ch:
			if !ok {
				return
			}
			if err := writeBusEvent(ctx, conn, evt); err != nil {
				return
			}
		}
	}
}

func writeBusEvent(ctx context.Context, conn *websocket.Conn, evt bus.Event) error {
	data, err := json.Marshal(evt)
	if err != nil {
		slog.Error("marshal event", "err", err)
		return nil
	}
	return conn.Write(ctx, websocket.MessageText, data)
}
