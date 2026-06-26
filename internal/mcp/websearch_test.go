package mcp

import (
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/paths"
)

func TestRemoveGlobalWebsearch(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MINICODE_DATA_DIR", dir)

	path := paths.GlobalMCPConfigPath()
	if err := SaveFile(path, &FileConfig{
		MCPServers: map[string]ServerEntry{
			WebsearchServerID: {Command: "mcp-websearch-server"},
			"other":           {Command: "echo"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	if err := RemoveGlobalWebsearch(); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := cfg.MCPServers[WebsearchServerID]; ok {
		t.Fatal("expected websearch entry removed")
	}
	if _, ok := cfg.MCPServers["other"]; !ok {
		t.Fatal("expected other entry preserved")
	}
}
