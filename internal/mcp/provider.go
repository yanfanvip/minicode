package mcp

import (
	"context"
	"time"
)

// ToolProvider exposes MCP tools to the agent loop.
type ToolProvider interface {
	Tools() map[string]ToolDef
	CallTool(ctx context.Context, name string, arguments map[string]any) (string, time.Duration, error)
}

var (
	_ ToolProvider = (*Client)(nil)
	_ ToolProvider = (*Hub)(nil)
)
