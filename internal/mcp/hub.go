package mcp

import (
	"context"
	"fmt"
	"log/slog"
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

func NewHub() *Hub {
	return &Hub{
		servers:   make(map[string]*Client),
		tools:     make(map[string]ToolDef),
		toolOwner: make(map[string]string),
	}
}

// ConnectAll connects to the given servers, skipping failures with logging.
func (h *Hub) ConnectAll(ctx context.Context, servers []ResolvedServer) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.closeLocked()

	var firstErr error
	for _, s := range servers {
		cfg, err := PrepareServerConfig(s.Config)
		if err != nil {
			slog.Debug("mcp server skipped", "id", s.ID, "err", err)
			if firstErr == nil {
				firstErr = fmt.Errorf("%s: %w", s.ID, err)
			}
			continue
		}
		client, err := NewClient(ctx, cfg)
		if err != nil {
			slog.Debug("mcp server connect failed", "id", s.ID, "err", err)
			if firstErr == nil {
				firstErr = fmt.Errorf("%s: %w", s.ID, err)
			}
			continue
		}
		h.servers[s.ID] = client
		for name, td := range client.Tools() {
			key := QualifyToolName(s.ID, name)
			desc := td.Description
			if desc == "" {
				desc = fmt.Sprintf("MCP tool from %s", s.ID)
			}
			h.tools[key] = ToolDef{
				Name:        key,
				Description: desc,
				InputSchema: td.InputSchema,
			}
			h.toolOwner[key] = s.ID
		}
		slog.Debug("mcp server connected", "id", s.ID, "tools", len(client.Tools()))
	}
	if len(h.servers) == 0 && len(servers) > 0 && firstErr != nil {
		return firstErr
	}
	return nil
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

func (h *Hub) ServerIDs() []string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	ids := make([]string, 0, len(h.servers))
	for id := range h.servers {
		ids = append(ids, id)
	}
	return ids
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
