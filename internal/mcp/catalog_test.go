package mcp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestCatalogRoundTrip persists instructions + tool list and reloads them, which
// is what lets the system prompt carry MCP instructions without a connection.
func TestCatalogRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp-catalog.json")
	cat := LoadCatalog(path)
	cat.Set("github", "Use the github tools for issues.", map[string]ToolDef{
		"search": {Name: "search", Description: "Search issues", InputSchema: json.RawMessage(`{"type":"object"}`)},
		"create": {Name: "create", Description: "Create issue"},
	})
	cat.SetError("slack", "dial tcp: connection refused")
	if err := SaveCatalog(path, cat); err != nil {
		t.Fatalf("save catalog: %v", err)
	}

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("catalog file missing: %v", err)
	}

	loaded := LoadCatalog(path)
	srv := loaded.Server("github")
	if srv == nil {
		t.Fatal("github entry lost")
	}
	if srv.Instructions != "Use the github tools for issues." {
		t.Fatalf("instructions = %q", srv.Instructions)
	}
	if srv.ToolCount() != 2 {
		t.Fatalf("tool count = %d, want 2", srv.ToolCount())
	}
	names := srv.ToolNames()
	if names[0] != "create" || names[1] != "search" {
		t.Fatalf("tool names not sorted: %v", names)
	}
	if loaded.Server("slack").LastError == "" {
		t.Fatal("last error not cached")
	}
	if got := loaded.TotalToolCount(); got != 2 {
		t.Fatalf("total tool count = %d, want 2", got)
	}
}

// TestCatalogPrune drops cache entries for servers no longer configured.
func TestCatalogPrune(t *testing.T) {
	cat := &Catalog{Servers: map[string]*CatalogServer{
		"a": {Tools: []CatalogTool{{Name: "t"}}},
		"b": {},
	}}
	if changed := cat.Prune(map[string]bool{"a": true}); !changed {
		t.Fatal("prune should report a change")
	}
	if cat.Server("b") != nil {
		t.Fatal("server b should be pruned")
	}
	if cat.Server("a") == nil {
		t.Fatal("server a should survive")
	}
	if changed := cat.Prune(map[string]bool{"a": true}); changed {
		t.Fatal("second prune should be a no-op")
	}
}

// TestLazyProviderNoConnectOnConfigure is the core contract: configuring
// servers must not dial anything — the settings page and the prompt only read
// the catalog.
func TestLazyProviderNoConnectOnConfigure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp-catalog.json")
	cat := &Catalog{Servers: map[string]*CatalogServer{
		"github": {Instructions: "hint", Tools: []CatalogTool{{Name: "search", Description: "d"}}},
	}}
	if err := SaveCatalog(path, cat); err != nil {
		t.Fatalf("save: %v", err)
	}

	p := NewLazyProvider(path)
	// A bogus command would fail loudly if anything tried to connect.
	p.Configure([]ResolvedServer{{ID: "github", Config: ServerConfig{Command: "/nonexistent/mcp-server"}}})

	if got := p.ConnectedCount(); got != 0 {
		t.Fatalf("connected count = %d, want 0", got)
	}
	servers := p.Servers()
	if len(servers) != 1 {
		t.Fatalf("servers = %d, want 1", len(servers))
	}
	if servers[0].Instructions != "hint" {
		t.Fatalf("instructions = %q", servers[0].Instructions)
	}
	if servers[0].ToolCount() != 1 {
		t.Fatalf("tool count = %d, want 1 (from catalog)", servers[0].ToolCount())
	}
	if servers[0].Connected {
		t.Fatal("server must not be connected after Configure")
	}
}

// TestLazyProviderConfigureDropsRemovedServersAndCatalog verifies a removed
// server disappears from both the server set and the persisted catalog.
func TestLazyProviderConfigureDropsRemovedServersAndCatalog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp-catalog.json")
	if err := SaveCatalog(path, &Catalog{Servers: map[string]*CatalogServer{
		"gone": {Tools: []CatalogTool{{Name: "t"}}},
	}}); err != nil {
		t.Fatalf("save: %v", err)
	}
	p := NewLazyProvider(path)
	p.Configure([]ResolvedServer{{ID: "gone", Config: ServerConfig{Command: "x"}}})
	p.Configure(nil)

	if got := len(p.Servers()); got != 0 {
		t.Fatalf("servers = %d, want 0", got)
	}
	if p.Catalog().Server("gone") != nil {
		t.Fatal("removed server should be pruned from the catalog")
	}
	reloaded := LoadCatalog(path)
	if reloaded.Server("gone") != nil {
		t.Fatal("prune was not persisted")
	}
}

// TestLazyProviderUnknownServer rejects calls to unconfigured servers.
func TestLazyProviderUnknownServer(t *testing.T) {
	p := NewLazyProvider(filepath.Join(t.TempDir(), "c.json"))
	p.Configure([]ResolvedServer{{ID: "ok", Config: ServerConfig{Command: "x"}}})
	if _, err := p.ListTools(context.Background(), "nope"); err == nil {
		t.Fatal("expected error for unknown server")
	}
}

// TestLazyProviderCloseAllKeepsUsable: closing connections on demand must not
// shut the provider down — the next use reconnects lazily.
func TestLazyProviderCloseAllKeepsUsable(t *testing.T) {
	p := NewLazyProvider(filepath.Join(t.TempDir(), "c.json"))
	p.Configure([]ResolvedServer{{ID: "ok", Config: ServerConfig{Command: "x"}}})
	p.CloseAll()
	if p.ConnectedCount() != 0 {
		t.Fatal("CloseAll should leave no connections")
	}
	// Not closed → a later EnsureConnected is allowed (and fails on the bogus
	// command rather than on "provider is closed").
	if err := p.EnsureConnected(context.Background(), "ok"); err == nil {
		t.Fatal("expected connect failure for an invalid command")
	}
}

// TestLazyProviderReapIdleClosesStaleConnections checks idle connections are
// dropped once they pass the idle window.
func TestLazyProviderReapIdleClosesStaleConnections(t *testing.T) {
	p := NewLazyProvider(filepath.Join(t.TempDir(), "c.json"))
	p.SetIdleTimeout(time.Minute)
	p.Configure([]ResolvedServer{{ID: "x", Config: ServerConfig{Command: "y"}}})
	p.mu.Lock()
	p.clients["x"] = &Client{}
	p.lastUsed["x"] = time.Now().Add(-2 * time.Minute)
	p.mu.Unlock()

	p.reapIdle(context.Background())
	if p.ConnectedCount() != 0 {
		t.Fatal("idle connection should be reaped")
	}
}
