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

// mcpManager owns the (lazy) MCP provider. Nothing is connected until the
// model actually uses a server: the settings page and the system prompt read
// the persisted catalog instead of dialing every configured server.
type mcpManager struct {
	mu       sync.Mutex
	provider *mcp.LazyProvider
	config   *mcp.FileConfig

	reaperCtx    context.Context
	reaperCancel context.CancelFunc
}

func newMCPManager() *mcpManager {
	return &mcpManager{}
}

// Provider returns the lazy MCP provider (implementing mcp.MetaProvider), or
// nil when MCP is not configured.
func (m *mcpManager) Provider() mcp.MetaProvider {
	p, _, err := m.ensureProvider(context.Background())
	if err != nil {
		slog.Warn("mcp provider unavailable", "err", err)
	}
	if p == nil {
		return nil
	}
	return p
}

// ClientFor keeps the legacy ToolProvider-shaped entry point for callers that
// expect a provider per directory; the provider itself is global and lazy.
func (m *mcpManager) ClientFor(ctx context.Context, _ string) mcp.MetaProvider {
	p, _, err := m.ensureProvider(ctx)
	if err != nil {
		slog.Warn("mcp provider unavailable", "err", err)
		return nil
	}
	return p
}

// Status reports the cached state: connected servers only count live
// connections, but the tool count comes from the catalog so the UI can show
// what is available without dialing anything.
func (m *mcpManager) Status(_ string) (connected bool, toolCount int, summary string) {
	p, _, err := m.ensureProvider(context.Background())
	if err != nil || p == nil {
		return false, 0, ""
	}
	servers := p.Servers()
	toolCount = 0
	for _, s := range servers {
		toolCount += s.ToolCount()
	}
	live := p.ConnectedIDs()
	if len(live) == 0 {
		return len(servers) > 0 && toolCount > 0, toolCount, fmt.Sprintf("%d 台（按需连接）", len(servers))
	}
	if len(live) == 1 {
		return true, toolCount, live[0]
	}
	return true, toolCount, fmt.Sprintf("%d servers", len(live))
}

// Reload drops all live connections and re-reads the config. It never connects:
// the connections are rebuilt on demand, so reload cannot block on a dead server.
func (m *mcpManager) Reload(_ context.Context, _ string) error {
	p, merged, err := m.ensureProvider(context.Background())
	if p != nil {
		p.CloseAll()
	}
	if err != nil {
		return err
	}
	_ = merged
	return nil
}

// Probe connects to the given (possibly unsaved) servers once to refresh the
// catalog. It is the only explicit "connect now" path (settings page test).
func (m *mcpManager) Probe(ctx context.Context, servers []mcp.ResolvedServer) map[string]string {
	p, _, err := m.ensureProvider(ctx)
	if p == nil {
		if err != nil {
			return map[string]string{"": err.Error()}
		}
		return nil
	}
	return p.ProbeServers(ctx, servers)
}

// Catalog returns the persisted catalog (instructions + cached tool lists).
func (m *mcpManager) Catalog() *mcp.Catalog {
	p, _, err := m.ensureProvider(context.Background())
	if p == nil || err != nil {
		return mcp.LoadCatalog(mcp.CatalogPath())
	}
	return p.Catalog()
}

// ConnectedSet returns the ids of servers that currently hold a live
// connection (empty when nothing is connected — the lazy default).
func (m *mcpManager) ConnectedSet() map[string]bool {
	p, _, err := m.ensureProvider(context.Background())
	out := map[string]bool{}
	if p == nil || err != nil {
		return out
	}
	for _, id := range p.ConnectedIDs() {
		out[id] = true
	}
	return out
}

func (m *mcpManager) CloseAll() {
	m.mu.Lock()
	p := m.provider
	cancel := m.reaperCancel
	m.reaperCancel = nil
	m.provider = nil
	m.config = nil
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if p != nil {
		p.Shutdown()
	}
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
			raw = mcp.DefaultFileTemplate()
			return raw, configPath, merged, nil
		}
		return "", configPath, nil, readErr
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		raw = mcp.DefaultFileTemplate()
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

// ensureProvider returns the lazy provider, configuring it from the current
// config file. Configure only disconnects servers that were removed or whose
// connection settings changed — it never dials.
func (m *mcpManager) ensureProvider(ctx context.Context) (*mcp.LazyProvider, *mcp.FileConfig, error) {
	merged, err := m.LoadConfig()
	if err != nil {
		return nil, nil, err
	}
	if merged == nil {
		merged = &mcp.FileConfig{}
	}

	servers := merged.EnabledServers()
	if len(servers) == 0 {
		if legacy := legacyEnvServers(); len(legacy) > 0 {
			servers = legacy
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.provider == nil {
		m.provider = mcp.NewLazyProvider(mcp.CatalogPath())
		reaperCtx, cancel := context.WithCancel(context.Background())
		m.reaperCtx = reaperCtx
		m.reaperCancel = cancel
		m.provider.Start(reaperCtx)
	}
	m.provider.Configure(servers)
	m.config = cloneFileConfig(merged)
	_ = ctx
	return m.provider, merged, nil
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
