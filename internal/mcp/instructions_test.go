package mcp

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEffectiveInstructions(t *testing.T) {
	if got := EffectiveInstructions("手动说明", "服务器说明"); got != "手动说明" {
		t.Fatalf("manual instructions must win, got %q", got)
	}
	if got := EffectiveInstructions("  ", "服务器说明"); got != "服务器说明" {
		t.Fatalf("blank manual must fall back to server instructions, got %q", got)
	}
	if got := EffectiveInstructions("", ""); got != "" {
		t.Fatalf("expected empty, got %q", got)
	}
}

// 三种传输（stdio / sse / http）都必须把 mcp.json 里人工填写的 instructions
// 带进 ServerConfig，且传输类型解析保持不变。
func TestEntryToServerConfigPreservesInstructionsAllTransports(t *testing.T) {
	cases := []struct {
		name      string
		entry     ServerEntry
		transport string
	}{
		{"stdio", ServerEntry{Command: "npx", Instructions: "stdio 用法说明"}, TransportStdio},
		{"sse", ServerEntry{URL: "https://example.com/sse", Type: "sse", Instructions: "sse 用法说明"}, TransportSSE},
		{"http", ServerEntry{URL: "https://example.com/mcp", Type: "http", Instructions: "http 用法说明"}, TransportHTTP},
		{"auto", ServerEntry{URL: "https://example.com/mcp", Instructions: "auto 用法说明"}, TransportAuto},
	}
	for _, tc := range cases {
		cfg := entryToServerConfig(tc.entry)
		if cfg.Transport != tc.transport {
			t.Fatalf("%s: transport = %q, want %q", tc.name, cfg.Transport, tc.transport)
		}
		if cfg.Instructions != tc.entry.Instructions {
			t.Fatalf("%s: instructions lost: %q", tc.name, cfg.Instructions)
		}
	}
}

// mcp.json 的 instructions 字段要能解析并读写回原样。
func TestConfigFileRoundTripsManualInstructions(t *testing.T) {
	raw := `{
  "mcpServers": {
    "local": {
      "type": "stdio",
      "command": "npx",
      "args": ["-y", "some-mcp"],
      "instructions": "先查 schema 再调用"
    },
    "remote": {
      "type": "http",
      "url": "https://example.com/mcp"
    }
  }
}`
	cfg, err := ParseRaw(raw)
	if err != nil {
		t.Fatalf("ParseRaw: %v", err)
	}
	if got := cfg.MCPServers["local"].Instructions; got != "先查 schema 再调用" {
		t.Fatalf("manual instructions not parsed: %q", got)
	}
	path := filepath.Join(t.TempDir(), "mcp.json")
	if err := SaveFile(path, cfg); err != nil {
		t.Fatalf("SaveFile: %v", err)
	}
	reloaded, err := LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	if got := reloaded.MCPServers["local"].Instructions; got != "先查 schema 再调用" {
		t.Fatalf("manual instructions lost on save/load: %q", got)
	}
	if got := reloaded.MCPServers["remote"].Instructions; got != "" {
		t.Fatalf("remote server should have no manual instructions, got %q", got)
	}
	// 解析后 enabledServers 也要带上 manual instructions。
	for _, s := range reloaded.EnabledServers() {
		if s.ID == "local" && s.Config.Instructions != "先查 schema 再调用" {
			t.Fatalf("EnabledServers lost manual instructions: %q", s.Config.Instructions)
		}
	}
}

// LazyProvider.Servers() 的 instructions：手动配置覆盖服务器返回值，
// 未手动配置时回退到 catalog 里缓存的服务器 initialize instructions。
func TestLazyProviderServersInstructionOverride(t *testing.T) {
	catPath := filepath.Join(t.TempDir(), "mcp-catalog.json")
	p := NewLazyProvider(catPath)
	p.catalog = &Catalog{Servers: map[string]*CatalogServer{
		"local": {Instructions: "服务器返回的说明"},
		"remote": {Instructions: "远端服务器返回的说明"},
	}}
	p.Configure([]ResolvedServer{
		{ID: "local", Config: ServerConfig{Transport: TransportStdio, Command: "npx", Instructions: "人工填写的说明"}},
		{ID: "remote", Config: ServerConfig{Transport: TransportHTTP, URL: "https://example.com/mcp"}},
		{ID: "plain", Config: ServerConfig{Transport: TransportSSE, URL: "https://example.com/sse"}},
	})
	byID := map[string]ServerInfo{}
	for _, info := range p.Servers() {
		byID[info.ID] = info
	}
	if got := byID["local"].Instructions; got != "人工填写的说明" {
		t.Fatalf("manual instructions must override server instructions, got %q", got)
	}
	if got := byID["remote"].Instructions; got != "远端服务器返回的说明" {
		t.Fatalf("server instructions lost, got %q", got)
	}
	if byID["plain"].Instructions != "" {
		t.Fatalf("unconfigured instructions expected empty, got %q", byID["plain"].Instructions)
	}
	if _, err := os.Stat(catPath); err == nil {
		// Configure 只在 Prune 发生变化时（这里没有移除条目）不落盘，因此不该有文件。
		t.Fatalf("unexpected catalog file write on configure: %s", catPath)
	}
}
