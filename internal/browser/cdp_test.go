package browser

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// tiny1x1PNG is a valid, minimal 1x1 transparent PNG, used as a stand-in
// screenshot payload.
const tiny1x1PNGBase64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="

// newFakeCDPServer starts an httptest server that speaks just enough of the
// CDP HTTP discovery + WebSocket JSON-RPC protocol to exercise this
// package's client logic end-to-end, without needing a real browser binary.
func newFakeCDPServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	var wsURL string // filled in once the server's own address is known

	mux.HandleFunc("/json/version", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"Browser":"fake-cdp/1.0"}`))
	})
	mux.HandleFunc("/json/new", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{
			"id":                   "target-1",
			"webSocketDebuggerUrl": wsURL,
		})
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
		serveFakeCDPConn(r.Context(), conn)
	})

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	wsURL = "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
	return srv
}

// serveFakeCDPConn answers just the CDP methods this package's Page API
// uses, simulating a browser that loads instantly and renders fixed content.
func serveFakeCDPConn(ctx context.Context, conn *websocket.Conn) {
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
			writeJSON(ctx, conn, map[string]any{"id": req.ID, "result": map[string]any{}})
		case "Page.navigate":
			writeJSON(ctx, conn, map[string]any{"id": req.ID, "result": map[string]any{}})
			// Fire the load event shortly after, like a real browser would.
			go func() {
				time.Sleep(10 * time.Millisecond)
				writeJSON(ctx, conn, map[string]any{"method": "Page.loadEventFired", "params": map[string]any{}})
			}()
		case "Page.captureScreenshot":
			writeJSON(ctx, conn, map[string]any{"id": req.ID, "result": map[string]any{"data": tiny1x1PNGBase64}})
		case "Runtime.evaluate":
			var p struct {
				Expression string `json:"expression"`
			}
			json.Unmarshal(req.Params, &p)
			value := "<html><body>fake page</body></html>"
			if strings.Contains(p.Expression, "title") {
				value = "Fake Title"
			}
			writeJSON(ctx, conn, map[string]any{
				"id": req.ID,
				"result": map[string]any{
					"result": map[string]any{"type": "string", "value": value},
				},
			})
		default:
			writeJSON(ctx, conn, map[string]any{"id": req.ID, "result": map[string]any{}})
		}
	}
}

func writeJSON(ctx context.Context, conn *websocket.Conn, v any) {
	data, _ := json.Marshal(v)
	_ = conn.Write(ctx, websocket.MessageText, data)
}

func TestOpen_NavigatesAndFetchesContent(t *testing.T) {
	t.Setenv("MINICODE_BROWSER_SETTLE_MS", "0")
	srv := newFakeCDPServer(t)
	t.Setenv("MINICODE_LIGHTPANDA_CDP_URL", srv.URL)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	page, err := Open(ctx, "https://example.com/")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer page.Close()

	html, err := page.OuterHTML(ctx)
	if err != nil {
		t.Fatalf("OuterHTML: %v", err)
	}
	if !strings.Contains(html, "fake page") {
		t.Fatalf("unexpected outer HTML: %q", html)
	}

	title, err := page.Title(ctx)
	if err != nil {
		t.Fatalf("Title: %v", err)
	}
	if title != "Fake Title" {
		t.Fatalf("unexpected title: %q", title)
	}

	png, err := page.Screenshot(ctx)
	if err != nil {
		t.Fatalf("Screenshot: %v", err)
	}
	want, _ := base64.StdEncoding.DecodeString(tiny1x1PNGBase64)
	if string(png) != string(want) {
		t.Fatalf("screenshot bytes did not decode to the expected fake PNG")
	}
}

func TestOpen_RejectsInvalidURL(t *testing.T) {
	if _, err := Open(context.Background(), "not-a-url"); err == nil {
		t.Fatal("expected an error for an invalid URL")
	}
	if _, err := Open(context.Background(), "file:///etc/passwd"); err == nil {
		t.Fatal("expected an error for a non-http(s) scheme")
	}
}

func TestValidatePageURL(t *testing.T) {
	cases := []struct {
		url string
		ok  bool
	}{
		{"https://example.com/", true},
		{"http://example.com/path?q=1", true},
		{"", false},
		{"   ", false},
		{"not a url", false},
		{"ftp://example.com/", false},
		{"file:///etc/passwd", false},
		{"javascript:alert(1)", false},
	}
	for _, c := range cases {
		err := ValidatePageURL(c.url)
		if c.ok && err != nil {
			t.Errorf("ValidatePageURL(%q): expected ok, got error %v", c.url, err)
		}
		if !c.ok && err == nil {
			t.Errorf("ValidatePageURL(%q): expected an error, got nil", c.url)
		}
	}
}

func TestFreePort_ReturnsUsablePort(t *testing.T) {
	port, err := freePort()
	if err != nil {
		t.Fatalf("freePort: %v", err)
	}
	if port <= 0 || port > 65535 {
		t.Fatalf("unexpected port: %d", port)
	}
}

func TestEnsureDaemon_UsesExternalCDPURL(t *testing.T) {
	srv := newFakeCDPServer(t)
	t.Setenv("MINICODE_LIGHTPANDA_CDP_URL", srv.URL)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	d, err := ensureDaemon(ctx)
	if err != nil {
		t.Fatalf("ensureDaemon: %v", err)
	}
	if d.baseURL != srv.URL {
		t.Fatalf("expected baseURL %q, got %q", srv.URL, d.baseURL)
	}
	// Must not touch the self-spawned-process singleton.
	if activeDaemon != nil {
		t.Fatal("external CDP URL path must not populate activeDaemon")
	}
}

func TestEnsureDaemon_UnreachableExternalURLErrors(t *testing.T) {
	t.Setenv("MINICODE_LIGHTPANDA_CDP_URL", "http://127.0.0.1:1")
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if _, err := ensureDaemon(ctx); err == nil {
		t.Fatal("expected an error connecting to an unreachable CDP URL")
	}
}
