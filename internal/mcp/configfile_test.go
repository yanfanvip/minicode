package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestParseEmptyObject(t *testing.T) {
	for _, raw := range []string{`{}`, `{"mcpServers": {}}`} {
		cfg, err := ParseRaw(raw)
		if err != nil {
			t.Fatalf("ParseRaw(%q): %v", raw, err)
		}
		if len(cfg.MCPServers) != 0 {
			t.Fatalf("ParseRaw(%q) servers = %+v", raw, cfg.MCPServers)
		}
		if len(cfg.EnabledServers()) != 0 {
			t.Fatalf("ParseRaw(%q) enabled = %+v", raw, cfg.EnabledServers())
		}
	}
}

func TestStripInvalidServers(t *testing.T) {
	cfg := &FileConfig{
		MCPServers: map[string]ServerEntry{
			"ok":    {Command: "node"},
			"other": {},
			"":      {Command: "node"},
		},
	}
	if !cfg.StripInvalidServers() {
		t.Fatal("expected changes")
	}
	if len(cfg.MCPServers) != 1 || cfg.MCPServers["ok"].Command != "node" {
		t.Fatalf("servers = %+v", cfg.MCPServers)
	}
}

func TestParseAndFormatFileConfig(t *testing.T) {
	raw := `{
  "mcpServers": {
    "fs": {
      "command": "npx",
      "args": ["-y", "@modelcontextprotocol/server-filesystem", "/tmp"],
      "env": {"FOO": "bar"},
      "disabled": false
    }
  }
}`
	cfg, err := ParseRaw(raw)
	if err != nil {
		t.Fatal(err)
	}
	servers := cfg.EnabledServers()
	if len(servers) != 1 || servers[0].ID != "fs" {
		t.Fatalf("servers = %+v", servers)
	}
	if servers[0].Config.Command != "npx" {
		t.Fatalf("command = %q", servers[0].Config.Command)
	}

	formatted, err := FormatRaw(cfg)
	if err != nil {
		t.Fatal(err)
	}
	cfg2, err := ParseRaw(formatted)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg2.MCPServers) != 1 {
		t.Fatalf("roundtrip servers = %d", len(cfg2.MCPServers))
	}
}

func TestMergeConfigs(t *testing.T) {
	global := &FileConfig{MCPServers: map[string]ServerEntry{
		"a": {Command: "global"},
		"b": {Command: "global-b"},
	}}
	project := &FileConfig{MCPServers: map[string]ServerEntry{
		"a": {Command: "project"},
	}}
	merged := MergeConfigs(global, project)
	if merged.MCPServers["a"].Command != "project" {
		t.Fatalf("a = %q", merged.MCPServers["a"].Command)
	}
	if merged.MCPServers["b"].Command != "global-b" {
		t.Fatalf("b = %q", merged.MCPServers["b"].Command)
	}
}

func TestSaveAndLoadFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mcp.json")
	cfg := &FileConfig{
		MCPServers: map[string]ServerEntry{
			"test": {Command: "node", Args: []string{"server.js"}},
		},
	}
	if err := SaveFile(path, cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.MCPServers["test"].Command != "node" {
		t.Fatalf("loaded = %+v", loaded)
	}
}

func TestQualifyToolName(t *testing.T) {
	q := QualifyToolName("ogden", "query_codebase")
	if q != "ogden__query_codebase" {
		t.Fatalf("qualified = %q", q)
	}
	id, name, ok := SplitToolName(q)
	if !ok || id != "ogden" || name != "query_codebase" {
		t.Fatalf("split = %q %q %v", id, name, ok)
	}
}

func TestLegacySingleToFile(t *testing.T) {
	cfg := LegacySingleToFile("C:\\tools\\ogden.exe", "mcp serve", "A=1\nB=2")
	if cfg.MCPServers["default"].Command != "C:\\tools\\ogden.exe" {
		t.Fatalf("command = %q", cfg.MCPServers["default"].Command)
	}
	if !cfg.MCPServers["default"].Disabled {
		t.Fatal("legacy migration should start disabled")
	}
	if cfg.MCPServers["default"].Env["A"] != "1" {
		t.Fatalf("env = %v", cfg.MCPServers["default"].Env)
	}
	data, _ := json.Marshal(cfg)
	_ = data
	_ = os.Getenv
}

func TestSanitizeAutoDisable(t *testing.T) {
	cfg := &FileConfig{
		MCPServers: map[string]ServerEntry{
			"missing": {Command: "definitely-not-a-real-binary-xyz"},
			"ok":      {Command: os.Getenv("COMSPEC")},
		},
	}
	if os.Getenv("COMSPEC") == "" {
		t.Skip("COMSPEC not set")
	}
	if !SanitizeAutoDisable(cfg) {
		t.Fatal("expected changes")
	}
	if !cfg.MCPServers["missing"].Disabled {
		t.Fatal("missing command should be disabled")
	}
	if cfg.MCPServers["ok"].Disabled {
		t.Fatal("valid command should stay enabled")
	}
	if len(cfg.EnabledServers()) != 1 {
		t.Fatalf("enabled = %+v", cfg.EnabledServers())
	}
}
