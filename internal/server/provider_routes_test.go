package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/provider"
)

// newTestServer builds a Server backed by temp DBs and an empty registry,
// suitable for exercising the provider/config/models HTTP handlers in process.
func newTestServer(t *testing.T) *Server {
	t.Helper()
	// Neutralize any provider env vars so the test is deterministic regardless
	// of the developer's shell.
	for _, k := range []string{
		"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "OPENAI_BASE_URL",
		"OPENROUTER_API_KEY", "OLLAMA_API_KEY", "OLLAMA_BASE_URL",
	} {
		t.Setenv(k, "")
	}

	tmp := t.TempDir()
	pdb, err := db.Open(filepath.Join(tmp, "minicode.db"))
	if err != nil {
		t.Fatalf("open project db: %v", err)
	}
	t.Cleanup(func() { pdb.Close() })
	gdb, err := db.Open(filepath.Join(tmp, "config.db"))
	if err != nil {
		t.Fatalf("open global db: %v", err)
	}
	t.Cleanup(func() { gdb.Close() })

	return &Server{
		globalDB: gdb,
		pool:     NewWorkspacePool(nil),
		registry: provider.NewRegistry(),
		dir:      tmp,
	}
}

func modelCount(t *testing.T, h http.Handler) int {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/models", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/models = %d, want 200", rec.Code)
	}
	body := decodeTestBody(t, rec)
	var models []map[string]any
	if err := json.Unmarshal(body, &models); err != nil {
		t.Fatalf("decode models: %v (body: %s)", err, string(body))
	}
	return len(models)
}

func enabledProviderModels(t *testing.T, h http.Handler, providerID string) int {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/models", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/models = %d, want 200", rec.Code)
	}
	body := decodeTestBody(t, rec)
	var models []map[string]any
	if err := json.Unmarshal(body, &models); err != nil {
		t.Fatalf("decode models: %v (body: %s)", err, string(body))
	}
	n := 0
	for _, m := range models {
		if m["providerId"] == providerID && m["enabled"] == true {
			n++
		}
	}
	return n
}

// decodeTestBody decodes a test response body, handling Base64-encoded responses
// that the server produces to avoid antivirus false-positive detection.
func decodeTestBody(t *testing.T, rec *httptest.ResponseRecorder) []byte {
	t.Helper()
	raw := rec.Body.Bytes()
	if rec.Header().Get("X-Content-Encoded") == "base64" {
		decoded, err := base64.StdEncoding.DecodeString(string(raw))
		if err != nil {
			t.Fatalf("decode base64 response: %v", err)
		}
		return decoded
	}
	return raw
}

// TestSetProviderConfigHotReload verifies the core onboarding chain end-to-end at
// the HTTP layer: with no provider configured the model list is empty; after
// POSTing an Anthropic key the provider hot-reloads in place and its models
// appear immediately — no restart.
func TestSetProviderConfigHotReload(t *testing.T) {
	srv := newTestServer(t)
	h := srv.routes()

	if n := modelCount(t, h); n == 0 {
		t.Fatalf("expected catalog models before configuring a provider, got 0")
	}

	before := enabledProviderModels(t, h, "anthropic")

	rec := httptest.NewRecorder()
	body := strings.NewReader(`{"apiKey":"sk-ant-dummy"}`)
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/providers/config/anthropic", body))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST set provider = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}

	if n := enabledProviderModels(t, h, "anthropic"); n <= before {
		t.Fatalf("expected Anthropic models to become enabled after saving the key (hot-reload), before=%d after=%d", before, n)
	}

	// And the masked GET should now report the key as set.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/providers/config", nil))
	cfgBody := decodeTestBody(t, rec)
	var cfgs []map[string]any
	if err := json.Unmarshal(cfgBody, &cfgs); err != nil {
		t.Fatalf("decode provider configs: %v", err)
	}
	var anthropicSet bool
	for _, c := range cfgs {
		if c["providerId"] == "anthropic" && c["apiKey"] == "__SET__" {
			anthropicSet = true
		}
	}
	if !anthropicSet {
		t.Fatalf("expected anthropic apiKey to be masked as __SET__, got %v", cfgs)
	}
}

// TestValidateProviderConfigStructure verifies the validate endpoint always
// returns a well-formed {ok,error} body. A pre-cancelled request context makes
// the underlying provider call fail fast, so the test needs no network and is
// deterministic.
func TestValidateProviderConfigStructure(t *testing.T) {
	srv := newTestServer(t)
	h := srv.routes()

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // force the validation call to fail immediately

	req := httptest.NewRequest(
		http.MethodPost,
		"/api/providers/config/anthropic/validate",
		strings.NewReader(`{"apiKey":"whatever"}`),
	).WithContext(ctx)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("validate = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	validateBody := decodeTestBody(t, rec)
	var res struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(validateBody, &res); err != nil {
		t.Fatalf("decode validate result: %v (body: %s)", err, string(validateBody))
	}
	if res.OK {
		t.Fatal("expected ok=false for a cancelled validation call")
	}
	if res.Error == "" {
		t.Fatal("expected a non-empty error message on failure")
	}
}
