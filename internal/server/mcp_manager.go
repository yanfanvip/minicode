package server

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"

	"github.com/prasenjeet-symon/minicode/internal/mcp"
	"github.com/prasenjeet-symon/minicode/internal/paths"
)

type mcpManager struct {
	mu     sync.Mutex
	hub    *mcp.Hub
	config *mcp.FileConfig
}

func newMCPManager() *mcpManager {
	return &mcpManager{}
}

func (m *mcpManager) ClientFor(ctx context.Context, _ string) mcp.ToolProvider {
	hub, _, err := m.ensureHub(ctx)
	if err != nil {
		slog.Warn("mcp hub unavailable", "err", err)
		return nil
	}
	return hub
}

func (m *mcpManager) Status(_ string) (connected bool, toolCount int, summary string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.hub == nil || m.hub.ConnectedCount() == 0 {
		return false, 0, ""
	}
	count := len(m.hub.Tools())
	ids := m.hub.ServerIDs()
	if len(ids) == 1 {
		return true, count, ids[0]
	}
	return true, count, fmt.Sprintf("%d servers", len(ids))
}

func (m *mcpManager) Reload(ctx context.Context, _ string) error {
	m.mu.Lock()
	if m.hub != nil {
		m.hub.Close()
		m.hub = nil
	}
	m.config = nil
	m.mu.Unlock()
	_, _, err := m.ensureHub(ctx)
	return err
}

func (m *mcpManager) CloseAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.hub != nil {
		m.hub.Close()
		m.hub = nil
	}
	m.config = nil
}

func (m *mcpManager) ConfigPaths(_ string) (project, global string) {
	p := paths.GlobalMCPConfigPath()
	return p, p
}

func (m *mcpManager) LoadConfig() (*mcp.FileConfig, error) {
	globalPath := paths.GlobalMCPConfigPath()
	cfg, err := mcp.LoadFile(globalPath)
	if err != nil {
		return nil, err
	}
	mcp.SanitizeAutoDisable(cfg)
	return cfg, nil
}

func (m *mcpManager) ReadRawConfig(_ string) (raw string, configPath string, merged *mcp.FileConfig, err error) {
	configPath = paths.GlobalMCPConfigPath()
	merged, err = m.LoadConfig()
	if err != nil {
		return "", configPath, nil, err
	}

	data, readErr := os.ReadFile(configPath)
	if readErr != nil {
		if os.IsNotExist(readErr) {
			raw = mcp.DefaultFileTemplate("")
			return raw, configPath, merged, nil
		}
		return "", configPath, nil, readErr
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		raw = mcp.DefaultFileTemplate("")
	} else {
		raw = string(data)
	}
	return raw, configPath, merged, nil
}

func (m *mcpManager) SaveRawConfig(_ string, raw string) (*mcp.FileConfig, error) {
	cfg, err := mcp.ParseRaw(raw)
	if err != nil {
		return nil, err
	}
	configPath := paths.GlobalMCPConfigPath()
	if err := mcp.SaveFile(configPath, cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

func (m *mcpManager) ensureHub(ctx context.Context) (*mcp.Hub, *mcp.FileConfig, error) {
	merged, err := m.LoadConfig()
	if err != nil {
		return nil, nil, err
	}

	servers := merged.EnabledServers()
	if len(servers) == 0 {
		if legacy := legacyEnvServers(); len(legacy) > 0 {
			servers = legacy
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.hub != nil && m.config != nil {
		if configsEqual(m.config, merged) && m.hub.ConnectedCount() > 0 {
			return m.hub, merged, nil
		}
		if m.hub != nil {
			m.hub.Close()
		}
	}

	hub := mcp.NewHub()
	if len(servers) > 0 {
		if err := hub.ConnectAll(ctx, servers); err != nil && hub.ConnectedCount() == 0 {
			m.hub = hub
			m.config = cloneFileConfig(merged)
			return hub, merged, err
		}
	}

	m.hub = hub
	m.config = cloneFileConfig(merged)
	return hub, merged, nil
}

func legacyEnvServers() []mcp.ResolvedServer {
	if !strings.EqualFold(os.Getenv("MINICODE_MCP_ENABLED"), "true") {
		return nil
	}
	envCfg := mcp.ConfigFromEnv()
	return []mcp.ResolvedServer{{
		ID:     "env",
		Config: envCfg,
	}}
}

func configsEqual(a, b *mcp.FileConfig) bool {
	if a == nil || b == nil {
		return a == b
	}
	rawA, errA := mcp.FormatRaw(a)
	rawB, errB := mcp.FormatRaw(b)
	if errA != nil || errB != nil {
		return false
	}
	return rawA == rawB
}

func cloneFileConfig(c *mcp.FileConfig) *mcp.FileConfig {
	if c == nil {
		return nil
	}
	out := &mcp.FileConfig{MCPServers: make(map[string]mcp.ServerEntry, len(c.MCPServers))}
	for id, e := range c.MCPServers {
		entry := e
		if e.Env != nil {
			entry.Env = make(map[string]string, len(e.Env))
			for k, v := range e.Env {
				entry.Env[k] = v
			}
		}
		if e.Args != nil {
			entry.Args = append([]string(nil), e.Args...)
		}
		out.MCPServers[id] = entry
	}
	return out
}

func probeMCPFile(ctx context.Context, cfg *mcp.FileConfig) (connected int, toolCount int, toolNames []string, errors map[string]string) {
	errors = map[string]string{}
	for _, s := range cfg.EnabledServers() {
		prepared, err := mcp.PrepareServerConfig(s.Config)
		if err != nil {
			errors[s.ID] = err.Error()
			continue
		}
		client, err := mcp.NewClient(ctx, prepared)
		if err != nil {
			errors[s.ID] = err.Error()
			continue
		}
		connected++
		for name := range client.Tools() {
			toolNames = append(toolNames, mcp.QualifyToolName(s.ID, name))
		}
		_ = client.Close()
	}
	toolCount = len(toolNames)
	return connected, toolCount, toolNames, errors
}

func serverStatusList(merged *mcp.FileConfig, hub *mcp.Hub, probeErrors map[string]string) []map[string]any {
	if merged == nil {
		return nil
	}
	ids := make([]string, 0, len(merged.MCPServers))
	for id := range merged.MCPServers {
		ids = append(ids, id)
	}
	for i := 0; i < len(ids); i++ {
		for j := i + 1; j < len(ids); j++ {
			if ids[j] < ids[i] {
				ids[i], ids[j] = ids[j], ids[i]
			}
		}
	}

	connectedSet := map[string]bool{}
	if hub != nil {
		for _, id := range hub.ServerIDs() {
			connectedSet[id] = true
		}
	}

	var out []map[string]any
	for _, id := range ids {
		entry := merged.MCPServers[id]
		if strings.TrimSpace(id) == "" {
			continue
		}
		item := map[string]any{
			"id":        id,
			"transport": entry.TransportKind(),
			"command":   entry.Command,
			"args":      entry.Args,
			"env":       entry.Env,
			"url":       entry.URL,
			"headers":   entry.Headers,
			"type":      entry.Type,
			"disabled":  entry.Disabled,
			"connected": !entry.Disabled && connectedSet[id],
		}
		if errMsg, ok := probeErrors[id]; ok {
			item["error"] = errMsg
			item["connected"] = false
		}
		out = append(out, item)
	}
	return out
}
