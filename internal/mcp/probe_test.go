package mcp_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/mcp"
)

func TestProbeBingCNMCP(t *testing.T) {
	if os.Getenv("MINICODE_MCP_PROBE") == "" {
		t.Skip("set MINICODE_MCP_PROBE=1 to run")
	}
	prepared, err := mcp.PrepareServerConfig(mcp.ServerConfig{
		Command: "npx",
		Args:    []string{"-y", "bing-cn-mcp"},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Log("command:", prepared.Command)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	client, err := mcp.NewClient(ctx, prepared)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	t.Log("tools:", len(client.Tools()))
}
