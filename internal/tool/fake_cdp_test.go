package tool

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// tiny1x1PNGBase64 is a valid, minimal 1x1 transparent PNG.
const tiny1x1PNGBase64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="

// newFakeCDPServer starts an httptest server speaking just enough of the CDP
// HTTP discovery + WebSocket JSON-RPC protocol for the browser_screenshot /
// browser_extract tools to drive against, without needing a real Lightpanda
// binary (unavailable on this platform/CI). Mirrors internal/browser's own
// test fake — duplicated rather than shared to keep the packages decoupled.
func newFakeCDPServer(t *testing.T, outerHTML string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	var wsURL string

	mux.HandleFunc("/json/version", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"Browser":"fake-cdp/1.0"}`))
	})
	mux.HandleFunc("/json/new", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"id": "target-1", "webSocketDebuggerUrl": wsURL})
	})
	mux.HandleFunc("/json/close/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close(websocket.StatusNormalClosure, "done")
		serveFakeCDPConn(r.Context(), conn, outerHTML)
	})

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	wsURL = "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
	return srv
}

func serveFakeCDPConn(ctx context.Context, conn *websocket.Conn, outerHTML string) {
	writeJSON := func(v any) {
		data, _ := json.Marshal(v)
		_ = conn.Write(ctx, websocket.MessageText, data)
	}
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var req struct {
			ID     int64           `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(data, &req) != nil {
			continue
		}
		switch req.Method {
		case "Page.enable":
			writeJSON(map[string]any{"id": req.ID, "result": map[string]any{}})
		case "Page.navigate":
			writeJSON(map[string]any{"id": req.ID, "result": map[string]any{}})
			go func() {
				time.Sleep(10 * time.Millisecond)
				writeJSON(map[string]any{"method": "Page.loadEventFired", "params": map[string]any{}})
			}()
		case "Page.captureScreenshot":
			writeJSON(map[string]any{"id": req.ID, "result": map[string]any{"data": tiny1x1PNGBase64}})
		case "Runtime.evaluate":
			var p struct {
				Expression string `json:"expression"`
			}
			json.Unmarshal(req.Params, &p)
			value := outerHTML
			if strings.Contains(p.Expression, "title") {
				value = "Fake Title"
			}
			writeJSON(map[string]any{
				"id":     req.ID,
				"result": map[string]any{"result": map[string]any{"type": "string", "value": value}},
			})
		default:
			writeJSON(map[string]any{"id": req.ID, "result": map[string]any{}})
		}
	}
}
