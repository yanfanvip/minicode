package server

import (
	"path/filepath"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/mcp"
	"github.com/prasenjeet-symon/minicode/internal/paths"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

func TestLoadMergedConfigExplicitEmptyProject(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MINICODE_DATA_DIR", dir)

	workspace := filepath.Join(dir, "project")
	if err := mcp.SaveFile(paths.MCPConfigPath(workspace), &mcp.FileConfig{
		MCPServers: map[string]mcp.ServerEntry{},
	}); err != nil {
		t.Fatal(err)
	}
	if err := mcp.SaveFile(paths.GlobalMCPConfigPath(), &mcp.FileConfig{
		MCPServers: map[string]mcp.ServerEntry{
			"other": {Command: "echo"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	database, err := db.Open(filepath.Join(dir, "ws.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	if err := session.SetMCPConfig(database, &session.MCPConfig{
		Directory: workspace,
		Enabled:   true,
		Command:   "ogden",
		Args:      "mcp",
	}); err != nil {
		t.Fatal(err)
	}

	mgr := newMCPManager(database)
	merged, _, err := mgr.LoadMergedConfig(workspace)
	if err != nil {
		t.Fatal(err)
	}
	if len(merged.MCPServers) != 0 {
		t.Fatalf("expected empty merged config, got %+v", merged.MCPServers)
	}
	if len(merged.EnabledServers()) != 0 {
		t.Fatalf("expected no enabled servers, got %+v", merged.EnabledServers())
	}
}
