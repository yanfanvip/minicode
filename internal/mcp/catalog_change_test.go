package mcp

import (
	"encoding/json"
	"testing"
	"time"
)

// TestCatalogSetIfChangedSkipsIdentical: an unchanged tool list must not bump
// UpdatedAt or rewrite the cache — the catalog stays fixed across turns.
func TestCatalogSetIfChangedSkipsIdentical(t *testing.T) {
	cat := &Catalog{Servers: map[string]*CatalogServer{}}
	tools := map[string]ToolDef{
		"search": {Name: "search", Description: "Search", InputSchema: json.RawMessage(`{"type":"object"}`)},
		"create": {Name: "create", Description: "Create"},
	}
	cat.Set("srv", "hint", tools)
	before := cat.Server("srv").UpdatedAt.Add(-time.Hour)
	cat.Server("srv").UpdatedAt = before

	if cat.SetIfChanged("srv", "hint", tools) {
		t.Fatal("identical contents should not be reported as changed")
	}
	if got := cat.Server("srv").UpdatedAt; !got.Equal(before) {
		t.Fatalf("UpdatedAt changed on identical contents: %v -> %v", before, got)
	}
}

// TestCatalogSetIfChangedDetectsContentChange covers the blind spot of the old
// count-only comparison: same tool count, different tool contents.
func TestCatalogSetIfChangedDetectsContentChange(t *testing.T) {
	cat := &Catalog{Servers: map[string]*CatalogServer{}}
	cat.Set("srv", "hint", map[string]ToolDef{
		"a": {Name: "a", Description: "old"},
		"b": {Name: "b"},
	})

	changed := cat.SetIfChanged("srv", "hint", map[string]ToolDef{
		"a": {Name: "a", Description: "new"},
		"b": {Name: "b"},
	})
	if !changed {
		t.Fatal("same-count content change must be detected")
	}
	srv := cat.Server("srv")
	if srv.Tools[0].Description != "new" {
		t.Fatalf("cached description = %q, want new", srv.Tools[0].Description)
	}

	if !cat.SetIfChanged("srv", "new instructions", map[string]ToolDef{
		"a": {Name: "a", Description: "new"},
		"b": {Name: "b"},
	}) {
		t.Fatal("instructions change must be detected")
	}
}

// TestCatalogSetIfChangedClearsLastError: a successful connection with the same
// contents still updates the cache to drop the previous error.
func TestCatalogSetIfChangedClearsLastError(t *testing.T) {
	cat := &Catalog{Servers: map[string]*CatalogServer{}}
	cat.Set("srv", "hint", map[string]ToolDef{"a": {Name: "a"}})
	cat.SetError("srv", "connection refused")

	if !cat.SetIfChanged("srv", "hint", map[string]ToolDef{"a": {Name: "a"}}) {
		t.Fatal("clearing LastError must be reported as a change")
	}
	if got := cat.Server("srv").LastError; got != "" {
		t.Fatalf("LastError = %q, want empty", got)
	}
}

// TestChangedServers: only added servers or servers whose connection config
// changed are re-pulled; unchanged servers keep their cached catalog.
func TestChangedServers(t *testing.T) {
	oldServers := []ResolvedServer{
		{ID: "same", Config: ServerConfig{Command: "npx", Args: []string{"-y", "a"}}},
		{ID: "edited", Config: ServerConfig{Command: "npx", Args: []string{"-y", "b"}}},
	}
	newServers := []ResolvedServer{
		{ID: "same", Config: ServerConfig{Command: "npx", Args: []string{"-y", "a"}}},
		{ID: "edited", Config: ServerConfig{Command: "npx", Args: []string{"-y", "b2"}}},
		{ID: "added", Config: ServerConfig{Command: "npx", Args: []string{"-y", "c"}}},
	}

	changed := ChangedServers(oldServers, newServers)
	if len(changed) != 2 {
		t.Fatalf("changed = %v, want edited+added", changed)
	}
	got := map[string]bool{}
	for _, s := range changed {
		got[s.ID] = true
	}
	if got["same"] {
		t.Fatal("unchanged server must not be re-pulled")
	}
	if !got["edited"] || !got["added"] {
		t.Fatalf("changed ids = %v, want edited and added", got)
	}
	if got := ChangedServers(oldServers, oldServers); len(got) != 0 {
		t.Fatalf("no config change should yield no servers, got %v", got)
	}
}
