package mcp

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Hub connects to multiple MCP servers and exposes a unified tool namespace.
// Tool names are prefixed as "serverId/toolName" to avoid collisions.
type Hub struct {
	mu        sync.RWMutex
	servers   map[string]*Client
	tools     map[string]ToolDef
	toolOwner map[string]string // toolName -> serverID
}

// QualifyToolName returns the namespaced tool name exposed to the agent.
func QualifyToolName(serverID, toolName string) string {
	return serverID + "__" + toolName
}

// SplitToolName splits a qualified tool name back into server and tool.
func SplitToolName(qualified string) (serverID, toolName string, ok bool) {
	id, name, ok := strings.Cut(qualified, "__")
	return id, name, ok
}

func (h *Hub) Tools() map[string]ToolDef {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make(map[string]ToolDef, len(h.tools))
	for k, v := range h.tools {
		out[k] = v
	}
	return out
}

func (h *Hub) ConnectedCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.servers)
}

func (h *Hub) CallTool(ctx context.Context, name string, arguments map[string]any) (string, time.Duration, error) {
	rich, dur, err := h.CallToolRich(ctx, name, arguments)
	return rich.Text, dur, err
}

// CallToolRich implements RichCaller (text plus binary attachments).
func (h *Hub) CallToolRich(ctx context.Context, name string, arguments map[string]any) (RichToolResult, time.Duration, error) {
	h.mu.RLock()
	client, toolName, ok := h.routeClient(name)
	h.mu.RUnlock()
	if !ok || client == nil {
		return RichToolResult{}, 0, fmt.Errorf("unknown MCP tool: %s", name)
	}
	return client.CallToolRich(ctx, toolName, arguments)
}

func (h *Hub) routeClient(qualifiedName string) (*Client, string, bool) {
	serverID, toolName, ok := SplitToolName(qualifiedName)
	if !ok {
		return nil, "", false
	}
	client, ok := h.servers[serverID]
	if !ok || client == nil {
		return nil, "", false
	}
	if _, has := client.Tools()[toolName]; !has {
		return nil, "", false
	}
	return client, toolName, true
}

func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closeLocked()
}

func (h *Hub) closeLocked() {
	for id, c := range h.servers {
		if c != nil {
			_ = c.Close()
		}
		delete(h.servers, id)
	}
	h.tools = make(map[string]ToolDef)
	h.toolOwner = make(map[string]string)
}
