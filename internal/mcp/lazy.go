package mcp

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"
)

// 默认空闲回收参数。连接只在真正用到时建立，之后靠探活维持；空闲超过
// IdleTimeout 就断开，避免常驻的 MCP 子进程长期占用内存与句柄。
const (
	DefaultIdleTimeout  = 5 * time.Minute
	defaultPingInterval = 1 * time.Minute
	pingTimeout         = 8 * time.Second
)

// ServerInfo is a configuration + catalog view of one MCP server, handed to
// the agent's system prompt and the mcp meta tool. No connection is required
// to produce it.
type ServerInfo struct {
	ID string
	// Instructions are the server's initialize instructions (cached).
	Instructions string
	// Tools is the cached tool list (may be stale/empty for never-connected servers).
	Tools []CatalogTool
	// Connected reports whether a live connection currently exists.
	Connected bool
	// LastError is the most recent connection failure, if any.
	LastError string
	// LastUsed is when the server was last used (connected or called).
	LastUsed time.Time
}

// ToolCount returns the cached tool count.
func (s ServerInfo) ToolCount() int { return len(s.Tools) }

// ToolNames returns the cached tool names.
func (s ServerInfo) ToolNames() []string {
	names := make([]string, 0, len(s.Tools))
	for _, t := range s.Tools {
		names = append(names, t.Name)
	}
	sort.Strings(names)
	return names
}

// MetaProvider is the lazy MCP surface used by the agent loop and the mcp
// built-in tool: nothing is connected up front, tools are listed on demand and
// connections are closed after being idle.
type MetaProvider interface {
	// Servers lists configured servers with their cached instructions/tools.
	Servers() []ServerInfo
	// EnsureConnected dials a server if it isn't connected and refreshes the
	// catalog from the live tool list.
	EnsureConnected(ctx context.Context, serverID string) error
	// ListTools returns the live tool list (connecting on demand).
	ListTools(ctx context.Context, serverID string) ([]CatalogTool, error)
	// CallTool invokes one tool of one server (connecting on demand).
	CallTool(ctx context.Context, serverID, toolName string, arguments map[string]any) (string, time.Duration, error)
	// CloseServer closes a live connection (called automatically when idle).
	CloseServer(serverID string) error
	// Catalog returns a copy of the persisted catalog.
	Catalog() *Catalog
	// CloseAll closes every live connection (the provider stays usable and
	// reconnects on demand later).
	CloseAll()
}

// LazyProvider owns the MCP connections. It replaces the eager Hub: the
// settings page and the system prompt only read the catalog, and a connection
// exists only between "the model used this server" and "it went idle".
type LazyProvider struct {
	catalogPath  string
	idleTimeout  time.Duration
	pingInterval time.Duration

	mu         sync.Mutex
	servers    []ResolvedServer
	clients    map[string]*Client
	lastUsed   map[string]time.Time
	catalog    *Catalog
	catalogErr error
	closed     bool
}

// NewLazyProvider creates a provider backed by the catalog file at path
// (empty → CatalogPath()).
func NewLazyProvider(path string) *LazyProvider {
	if path == "" {
		path = CatalogPath()
	}
	return &LazyProvider{
		catalogPath:  path,
		idleTimeout:  DefaultIdleTimeout,
		pingInterval: defaultPingInterval,
		clients:      map[string]*Client{},
		lastUsed:     map[string]time.Time{},
		catalog:      LoadCatalog(path),
	}
}

// SetIdleTimeout overrides the idle disconnect window (5 minutes by default).
func (p *LazyProvider) SetIdleTimeout(d time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.idleTimeout = d
}

// Configure updates the configured server set. Servers that were removed (or
// whose connection config changed) are disconnected immediately; nothing is
// connected here — that stays lazy by design.
func (p *LazyProvider) Configure(servers []ResolvedServer) {
	newSpec := make(map[string]string, len(servers))
	for _, s := range servers {
		newSpec[s.ID] = configFingerprint(s.Config)
	}
	keep := make(map[string]bool, len(servers))
	for id := range newSpec {
		keep[id] = true
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	oldSpec := p.fingerprintsLocked()
	p.servers = append([]ResolvedServer(nil), servers...)

	for id, c := range p.clients {
		spec, stillConfigured := newSpec[id]
		if stillConfigured && spec == oldSpec[id] {
			continue
		}
		if c != nil {
			_ = c.Close()
		}
		delete(p.clients, id)
		delete(p.lastUsed, id)
		slog.Debug("mcp server dropped", "id", id, "configured", stillConfigured)
	}
	if p.catalog.Prune(keep) {
		p.saveLocked()
	}
	slog.Debug("mcp lazy provider configured", "servers", len(servers))
}

func (p *LazyProvider) fingerprintsLocked() map[string]string {
	out := make(map[string]string, len(p.servers))
	for _, s := range p.servers {
		out[s.ID] = configFingerprint(s.Config)
	}
	return out
}

// Servers implements MetaProvider.
func (p *LazyProvider) Servers() []ServerInfo {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]ServerInfo, 0, len(p.servers))
	for _, s := range p.servers {
		info := ServerInfo{ID: s.ID}
		serverInstructions := ""
		if cached := p.catalog.Server(s.ID); cached != nil {
			serverInstructions = cached.Instructions
			info.Tools = append(info.Tools, cached.Tools...)
			info.LastError = cached.LastError
		}
		// 人工配置的 instructions 覆盖服务器返回的（stdio 服务器常常不返回）。
		info.Instructions = EffectiveInstructions(s.Config.Instructions, serverInstructions)
		if _, ok := p.clients[s.ID]; ok {
			info.Connected = true
		}
		info.LastUsed = p.lastUsed[s.ID]
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Catalog implements MetaProvider.
func (p *LazyProvider) Catalog() *Catalog {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.catalog.Clone()
}

// serverConfig returns the configured server by id.
func (p *LazyProvider) serverConfigLocked(id string) (ResolvedServer, bool) {
	for _, s := range p.servers {
		if s.ID == id {
			return s, true
		}
	}
	return ResolvedServer{}, false
}

// EnsureConnected connects the server when needed and refreshes the catalog.
func (p *LazyProvider) EnsureConnected(ctx context.Context, serverID string) error {
	client, err := p.client(ctx, serverID)
	if err != nil {
		return err
	}
	p.refreshCatalogFrom(ctx, serverID, client)
	return nil
}

// client returns a live client for serverID, connecting lazily when needed.
func (p *LazyProvider) client(ctx context.Context, serverID string) (*Client, error) {
	p.mu.Lock()
	existing, hasClient := p.clients[serverID]
	spec, configured := p.serverConfigLocked(serverID)
	closed := p.closed
	p.mu.Unlock()

	if closed {
		return nil, fmt.Errorf("mcp provider is closed")
	}
	if !configured {
		return nil, fmt.Errorf("unknown MCP server: %s", serverID)
	}
	if hasClient && existing != nil {
		p.touch(serverID)
		return existing, nil
	}

	prepared, err := PrepareServerConfig(spec.Config)
	if err != nil {
		p.recordError(serverID, err)
		return nil, fmt.Errorf("prepare mcp server %q: %w", serverID, err)
	}
	connectCtx, cancel := context.WithTimeout(ctx, initTimeoutFor(prepared)+listToolsTimeoutFor(prepared))
	defer cancel()
	client, err := NewClient(connectCtx, prepared)
	if err != nil {
		p.recordError(serverID, err)
		return nil, err
	}

	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		_ = client.Close()
		return nil, fmt.Errorf("mcp provider is closed")
	}
	// Another goroutine may have connected while we were dialing — keep the
	// first one and discard ours so the server never sees two live clients.
	if cur, ok := p.clients[serverID]; ok && cur != nil {
		p.mu.Unlock()
		_ = client.Close()
		p.touch(serverID)
		return cur, nil
	}
	p.clients[serverID] = client
	p.lastUsed[serverID] = time.Now()
	if p.catalog.SetIfChanged(serverID, client.Instructions(), client.Tools()) {
		p.saveLocked()
	}
	p.mu.Unlock()

	slog.Info("mcp server connected on demand", "id", serverID, "tools", len(client.Tools()))
	return client, nil
}

// refreshCatalogFrom updates the catalog with the live client's state, but
// only writes when the instructions/tool list actually changed. The cache is
// fixed between connections: a new turn never rewrites it.
func (p *LazyProvider) refreshCatalogFrom(_ context.Context, serverID string, client *Client) {
	if client == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.catalog.SetIfChanged(serverID, client.Instructions(), client.Tools()) {
		slog.Debug("mcp catalog updated on connection", "id", serverID, "tools", len(client.Tools()))
		p.saveLocked()
	}
}

// ListTools implements MetaProvider.
func (p *LazyProvider) ListTools(ctx context.Context, serverID string) ([]CatalogTool, error) {
	if err := p.EnsureConnected(ctx, serverID); err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	cached := p.catalog.Server(serverID)
	if cached == nil {
		return nil, fmt.Errorf("mcp server %q has no tool list yet", serverID)
	}
	return append([]CatalogTool(nil), cached.Tools...), nil
}

// CallTool implements MetaProvider.
func (p *LazyProvider) CallTool(ctx context.Context, serverID, toolName string, arguments map[string]any) (string, time.Duration, error) {
	rich, dur, err := p.CallToolRich(ctx, serverID, toolName, arguments)
	return rich.Text, dur, err
}

// CallToolRich implements RichCaller: text content plus binary attachments.
func (p *LazyProvider) CallToolRich(ctx context.Context, serverID, toolName string, arguments map[string]any) (RichToolResult, time.Duration, error) {
	client, err := p.client(ctx, serverID)
	if err != nil {
		return RichToolResult{}, 0, err
	}
	if _, ok := client.Tools()[toolName]; !ok {
		return RichToolResult{}, 0, fmt.Errorf("mcp server %q has no tool named %q", serverID, toolName)
	}
	p.touch(serverID)
	rich, dur, callErr := client.CallToolRich(ctx, toolName, arguments)
	p.touch(serverID)
	return rich, dur, callErr
}

// touch records activity so the idle reaper keeps the connection alive.
func (p *LazyProvider) touch(serverID string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lastUsed[serverID] = time.Now()
}

// recordError stores a connection failure in the catalog (cached tools survive).
func (p *LazyProvider) recordError(serverID string, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err == nil {
		return
	}
	p.catalog.SetError(serverID, err.Error())
	p.saveLocked()
}

// CloseServer implements MetaProvider.
func (p *LazyProvider) CloseServer(serverID string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	client, ok := p.clients[serverID]
	if !ok || client == nil {
		return nil
	}
	delete(p.clients, serverID)
	delete(p.lastUsed, serverID)
	if err := client.Close(); err != nil {
		return err
	}
	slog.Debug("mcp server closed", "id", serverID, "reason", "explicit")
	return nil
}

// ProbeServers connects to the given (possibly unsaved) servers once, records
// their instructions/tool list in the catalog, closes them again and reports
// the per-server errors. This is the explicit "test connection" path: it never
// keeps a connection alive, so a probe cannot resurrect the eager-connect
// behaviour the lazy provider exists to avoid.
func (p *LazyProvider) ProbeServers(ctx context.Context, servers []ResolvedServer) map[string]string {
	errs := map[string]string{}
	for _, s := range servers {
		prepared, err := PrepareServerConfig(s.Config)
		if err != nil {
			errs[s.ID] = err.Error()
			p.recordError(s.ID, err)
			continue
		}
		probeCtx, cancel := context.WithTimeout(ctx, initTimeoutFor(prepared)+listToolsTimeoutFor(prepared))
		client, cerr := NewClient(probeCtx, prepared)
		cancel()
		if cerr != nil {
			errs[s.ID] = cerr.Error()
			p.recordError(s.ID, cerr)
			continue
		}
		p.mu.Lock()
		if p.catalog.SetIfChanged(s.ID, client.Instructions(), client.Tools()) {
			p.saveLocked()
		}
		p.mu.Unlock()
		_ = client.Close()
		slog.Debug("mcp server probed", "id", s.ID, "tools", len(client.Tools()))
	}
	return errs
}

// CloseAll implements MetaProvider: disconnect every live server, keep the
// configuration and cache so the next use reconnects on demand.
func (p *LazyProvider) CloseAll() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for id, c := range p.clients {
		if c != nil {
			_ = c.Close()
		}
		delete(p.clients, id)
		delete(p.lastUsed, id)
	}
}

// Shutdown permanently closes the provider (server shutdown): no reconnects.
func (p *LazyProvider) Shutdown() {
	p.CloseAll()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	p.servers = nil
}

// ConnectedCount reports how many servers currently hold a live connection.
func (p *LazyProvider) ConnectedCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.clients)
}

// ConnectedIDs returns the ids of currently connected servers.
func (p *LazyProvider) ConnectedIDs() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	ids := make([]string, 0, len(p.clients))
	for id := range p.clients {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// Start begins the idle reaper. It is idempotent per tick interval and stops
// when ctx is cancelled.
func (p *LazyProvider) Start(ctx context.Context) {
	tick := p.idleTimeout / 4
	if tick < 15*time.Second {
		tick = 15 * time.Second
	}
	go func() {
		t := time.NewTicker(tick)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				p.Shutdown()
				return
			case <-t.C:
				p.reapIdle(ctx)
			}
		}
	}()
}

// reapIdle closes connections that have been idle past idleTimeout and pings
// the ones that have been idle for a while, so a dead server is noticed
// without waiting for a tool call to fail.
func (p *LazyProvider) reapIdle(ctx context.Context) {
	now := time.Now()
	type probe struct {
		id     string
		client *Client
	}

	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	var toClose []string
	var toPing []probe
	for id, c := range p.clients {
		if c == nil {
			toClose = append(toClose, id)
			continue
		}
		idle := now.Sub(p.lastUsed[id])
		if idle >= p.idleTimeout {
			toClose = append(toClose, id)
			continue
		}
		if idle >= p.pingInterval {
			toPing = append(toPing, probe{id: id, client: c})
		}
	}
	p.mu.Unlock()

	for _, id := range toClose {
		p.mu.Lock()
		c := p.clients[id]
		delete(p.clients, id)
		delete(p.lastUsed, id)
		p.mu.Unlock()
		if c != nil {
			_ = c.Close()
		}
		slog.Info("mcp server disconnected after idle timeout", "id", id, "idle", p.idleTimeout.String())
	}

	for _, pr := range toPing {
		pingCtx, cancel := context.WithTimeout(ctx, pingTimeout)
		err := pr.client.Ping(pingCtx)
		cancel()
		if err != nil {
			slog.Info("mcp ping failed, dropping connection", "id", pr.id, "err", err)
			p.mu.Lock()
			if p.clients[pr.id] == pr.client {
				delete(p.clients, pr.id)
				delete(p.lastUsed, pr.id)
			}
			p.mu.Unlock()
			_ = pr.client.Close()
			continue
		}
		p.touch(pr.id)
	}
}

// saveLocked persists the catalog (caller holds p.mu).
func (p *LazyProvider) saveLocked() {
	if p.catalogPath == "" {
		return
	}
	if err := SaveCatalog(p.catalogPath, p.catalog); err != nil {
		if p.catalogErr == nil {
			slog.Warn("mcp catalog save failed", "path", p.catalogPath, "err", err)
		}
		p.catalogErr = err
		return
	}
	p.catalogErr = nil
}

// configFingerprint identifies a server connection config so a changed
// config.json entry can drop a stale live connection.
func configFingerprint(cfg ServerConfig) string {
	headers := ""
	if len(cfg.Headers) > 0 {
		keys := make([]string, 0, len(cfg.Headers))
		for k := range cfg.Headers {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			headers += k + "=" + cfg.Headers[k] + ";"
		}
	}
	return fmt.Sprintf("%s|%s|%v|%v|%s|%s", cfg.Transport, cfg.Command, cfg.Args, cfg.Env, cfg.URL, headers)
}

// ChangedServers returns the servers that are new or whose connection config
// changed compared with the previous set. Only these servers need their tool
// list pulled again: unchanged servers keep their cached catalog as is.
func ChangedServers(oldServers, newServers []ResolvedServer) []ResolvedServer {
	oldSpec := make(map[string]string, len(oldServers))
	for _, s := range oldServers {
		oldSpec[s.ID] = configFingerprint(s.Config)
	}
	var changed []ResolvedServer
	for _, s := range newServers {
		if spec, ok := oldSpec[s.ID]; !ok || spec != configFingerprint(s.Config) {
			changed = append(changed, s)
		}
	}
	return changed
}

var _ MetaProvider = (*LazyProvider)(nil)
