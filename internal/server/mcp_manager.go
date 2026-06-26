package server

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"

	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/mcp"
	"github.com/prasenjeet-symon/minicode/internal/paths"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

type mcpManager struct {
	mu      sync.Mutex
	db      *db.DB
	hubs    map[string]*mcp.Hub
	configs map[string]*mcp.FileConfig
}

func newMCPManager(database *db.DB) *mcpManager {
	return &mcpManager{
		db:      database,
		hubs:    make(map[string]*mcp.Hub),
		configs: make(map[string]*mcp.FileConfig),
	}
}

func (m *mcpManager) ClientFor(ctx context.Context, directory string) mcp.ToolProvider {
	hub, _, err := m.ensureHub(ctx, directory)
	if err != nil {
		slog.Warn("mcp hub unavailable", "directory", directory, "err", err)
		return nil
	}
	return hub
}

func (m *mcpManager) Status(directory string) (connected bool, toolCount int, summary string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	hub, ok := m.hubs[directory]
	if !ok || hub == nil || hub.ConnectedCount() == 0 {
		return false, 0, ""
	}
	count := len(hub.Tools())
	ids := hub.ServerIDs()
	if len(ids) == 1 {
		return true, count, ids[0]
	}
	return true, count, fmt.Sprintf("%d servers", len(ids))
}

func (m *mcpManager) Reload(ctx context.Context, directory string) error {
	m.mu.Lock()
	if hub, ok := m.hubs[directory]; ok {
		hub.Close()
		delete(m.hubs, directory)
	}
	delete(m.configs, directory)
	m.mu.Unlock()
	_, _, err := m.ensureHub(ctx, directory)
	return err
}

func (m *mcpManager) CloseAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for dir, hub := range m.hubs {
		if hub != nil {
			hub.Close()
		}
		delete(m.hubs, dir)
		delete(m.configs, dir)
	}
}

func (m *mcpManager) ConfigPaths(directory string) (project, global string) {
	return paths.MCPConfigPath(directory), paths.GlobalMCPConfigPath()
}

func (m *mcpManager) LoadMergedConfig(directory string) (*mcp.FileConfig, string, error) {
	globalPath := paths.GlobalMCPConfigPath()
	projectPath := paths.MCPConfigPath(directory)

	globalCfg, err := mcp.LoadFile(globalPath)
	if err != nil {
		return nil, projectPath, err
	}
	projectCfg, err := mcp.LoadFile(projectPath)
	if err != nil {
		return nil, projectPath, err
	}

	projectExists := projectConfigExists(projectPath)

	// Migrate legacy DB config only when the project file has never been created.
	if !projectExists {
		if legacy, err := session.GetMCPConfig(m.db, directory); err == nil && legacy.Enabled {
			projectCfg = mcp.LegacySingleToFile(legacy.Command, legacy.Args, legacy.ExtraEnv)
			if err := mcp.SaveFile(projectPath, projectCfg); err == nil {
				slog.Info("migrated legacy mcp db config to file (servers start disabled)", "path", projectPath)
				projectExists = true
			}
		}
	}

	if projectExists && mcp.SanitizeAutoDisable(projectCfg) {
		_ = mcp.SaveFile(projectPath, projectCfg)
	}

	var merged *mcp.FileConfig
	switch {
	case projectExists && len(projectCfg.MCPServers) == 0:
		// Explicit empty project config disables MCP for this workspace.
		merged = projectCfg
	default:
		merged = mcp.MergeConfigs(globalCfg, projectCfg)
	}
	mcp.SanitizeAutoDisable(merged)
	return merged, projectPath, nil
}

func (m *mcpManager) ReadRawConfig(directory string) (raw string, projectPath string, merged *mcp.FileConfig, err error) {
	merged, projectPath, err = m.LoadMergedConfig(directory)
	if err != nil {
		return "", projectPath, nil, err
	}

	data, readErr := os.ReadFile(projectPath)
	if readErr != nil {
		if os.IsNotExist(readErr) {
			raw = mcp.DefaultFileTemplate(directory)
			return raw, projectPath, merged, nil
		}
		return "", projectPath, nil, readErr
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		raw = mcp.DefaultFileTemplate(directory)
	} else {
		raw = string(data)
	}
	return raw, projectPath, merged, nil
}

func (m *mcpManager) SaveRawConfig(directory, raw string) (*mcp.FileConfig, error) {
	cfg, err := mcp.ParseRaw(raw)
	if err != nil {
		return nil, err
	}
	projectPath := paths.MCPConfigPath(directory)
	if err := mcp.SaveFile(projectPath, cfg); err != nil {
		return nil, err
	}
	// File config is authoritative; disable legacy DB toggle so it is not re-migrated.
	if m.db != nil && directory != "" {
		if legacy, err := session.GetMCPConfig(m.db, directory); err == nil && legacy.Enabled {
			legacy.Enabled = false
			_ = session.SetMCPConfig(m.db, legacy)
		}
	}
	return cfg, nil
}

func projectConfigExists(projectPath string) bool {
	_, err := os.Stat(projectPath)
	return err == nil
}

func (m *mcpManager) ensureHub(ctx context.Context, directory string) (*mcp.Hub, *mcp.FileConfig, error) {
	merged, projectPath, err := m.LoadMergedConfig(directory)
	if err != nil {
		return nil, nil, err
	}

	servers := merged.EnabledServers()
	if len(servers) == 0 && !projectConfigExists(projectPath) {
		// Env fallback only when no explicit project mcp.json exists.
		if legacy := legacyEnvServers(directory); len(legacy) > 0 {
			servers = legacy
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if existing, ok := m.hubs[directory]; ok && existing != nil && m.configs[directory] != nil {
		if configsEqual(m.configs[directory], merged) && existing.ConnectedCount() > 0 {
			return existing, merged, nil
		}
		if existing != nil {
			existing.Close()
		}
	}

	hub := mcp.NewHub()
	if len(servers) > 0 {
		if err := hub.ConnectAll(ctx, servers); err != nil && hub.ConnectedCount() == 0 {
			m.hubs[directory] = hub
			m.configs[directory] = cloneFileConfig(merged)
			return hub, merged, err
		}
	}

	m.hubs[directory] = hub
	m.configs[directory] = cloneFileConfig(merged)
	return hub, merged, nil
}

func legacyEnvServers(directory string) []mcp.ResolvedServer {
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
		if strings.TrimSpace(id) == "" || strings.TrimSpace(entry.Command) == "" {
			continue
		}
		item := map[string]any{
			"id":       id,
			"command":  entry.Command,
			"args":     entry.Args,
			"env":      entry.Env,
			"disabled": entry.Disabled,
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
