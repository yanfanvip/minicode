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

// RichCaller is an optional extension of MetaProvider: providers that can
// return tool attachments (images, audio, resource blobs) separately from
// text implement it. The mcp gateway tool type-asserts on it, so adding it
// does not force every MetaProvider (including test fakes) to grow a method.
type RichCaller interface {
	CallToolRich(ctx context.Context, serverID, toolName string, arguments map[string]any) (RichToolResult, time.Duration, error)
}

var _ RichCaller = (*LazyProvider)(nil)
