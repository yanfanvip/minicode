package server

import (
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/mcp"
	"github.com/prasenjeet-symon/minicode/internal/paths"
)

func TestLoadConfigGlobalOnly(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MINICODE_DATA_DIR", dir)

	if err := mcp.SaveFile(paths.GlobalMCPConfigPath(), &mcp.FileConfig{
		MCPServers: map[string]mcp.ServerEntry{
			"other": {Command: "echo"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	mgr := newMCPManager()
	cfg, err := mgr.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.MCPServers) != 1 {
		t.Fatalf("expected one global server, got %+v", cfg.MCPServers)
	}
	if _, ok := cfg.MCPServers["other"]; !ok {
		t.Fatalf("expected global server 'other', got %+v", cfg.MCPServers)
	}
}
