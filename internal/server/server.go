package server

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/agent"
	"github.com/prasenjeet-symon/minicode/internal/bus"
	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/indexer"
	"github.com/prasenjeet-symon/minicode/internal/mcp"
	"github.com/prasenjeet-symon/minicode/internal/memory"
	"github.com/prasenjeet-symon/minicode/internal/note"
	"github.com/prasenjeet-symon/minicode/internal/paths"
	"github.com/prasenjeet-symon/minicode/internal/plan"
	"github.com/prasenjeet-symon/minicode/internal/provider"
	"github.com/prasenjeet-symon/minicode/internal/session"
	"github.com/prasenjeet-symon/minicode/internal/terminal"
	"github.com/prasenjeet-symon/minicode/internal/tool"
)

// ServerMode determines the operational mode of the server.
type ServerMode string

const (
	ModeBuild ServerMode = "build"
	ModePlan  ServerMode = "plan"
)

type Server struct {
	port       int
	dir        string
	mode       ServerMode
	listenType ListenType
	webRoot    string
	socketPath string
	globalDB   *db.DB // global config (providers, models, memory/search settings, …)
	pool       *WorkspacePool
	bus        *bus.Bus
	registry   *provider.Registry
	defaultProvider provider.Provider
	loopRunner  *agent.LoopRunner
	mcpManager  *mcpManager

	// Track running agent loops so they can be cancelled on abort
	mu           sync.Mutex
	running      map[session.SessionID]context.CancelFunc
	runningToken map[session.SessionID]uint64 // prevents goroutine from deleting a newer cancel
	nextToken    uint64

	// Track the active call graph build (protected by cgBuildMu)
	cgBuildMu      sync.Mutex
	cgBuildRunning bool
	cgBuildDir     string

	// searchUsed tracks the latest user message that consumed web_search per session.
	searchUsedMu sync.Mutex
	searchUsed   map[session.SessionID]session.MessageID

	// gitMu serializes all repo-level git operations (worktree add/remove/prune,
	// branch creation) to prevent concurrent writes from corrupting .git metadata.
	gitMu sync.Mutex

	// docindexMu protects docindexRunning.
	docindexMu       sync.Mutex
	docindexRunning  bool
	indexerProgress  *indexer.ProgressTracker // nil when not indexing

	terminalMgr *terminal.Manager
}

// Options configures a Server instance.
type Options struct {
	Port       int
	Dir        string
	Mode       ServerMode
	ListenType string // "tcp" (default) or "sockets"
	WebRoot    string // e.g. "/app/minicode"
}

func New(opts Options) *Server {
	return &Server{
		port:       opts.Port,
		dir:        opts.Dir,
		mode:       opts.Mode,
		listenType: normalizeListenType(opts.ListenType),
		webRoot:    normalizeWebRoot(opts.WebRoot),
		running:    make(map[session.SessionID]context.CancelFunc),
		runningToken: make(map[session.SessionID]uint64),
	}
}

func (s *Server) Start() error {
	logLifecycle("MiniCode 正在启动…")

	globalDBPath := paths.GlobalConfigDB()
	if err := os.MkdirAll(filepath.Dir(globalDBPath), 0o755); err != nil {
		return fmt.Errorf("create global config dir: %w", err)
	}
	globalDatabase, err := db.Open(globalDBPath)
	if err != nil {
		return fmt.Errorf("open global config database: %w", err)
	}
	s.globalDB = globalDatabase
	logLifecycle("已打开全局配置库", "path", globalDBPath)

	s.pool = NewWorkspacePool(s.openWorkspaceMemory)
	if _, err := s.pool.Open(s.dir); err != nil {
		return fmt.Errorf("open default workspace: %w", err)
	}
	logLifecycle("已打开工作区", "dir", s.dir)

	s.bus = bus.New(256)
	s.terminalMgr = terminal.NewManager()

	// Initialize provider registry from DB-stored credentials + environment
	// variables (env takes precedence). Built here at startup and rebuilt in
	// place by reloadProviders() when credentials change at runtime.
	registry := provider.NewRegistry()
	providerMap := s.loadProviderMap()
	for _, p := range providerMap {
		registry.Register(p)
	}
	logLifecycle("已加载 LLM 提供商", "count", len(providerMap), "providers", registry.List())

	// Initialize global tools (web search) — workspace tools are per-project in the pool.
	toolRegistry := tool.NewRegistry()
	toolRegistry.Register(tool.WebSearchTool{Run: s.runWebSearch})

	s.mcpManager = newMCPManager()

	if s.webSearchEnabled(globalDatabase) {
		if err := mcp.RemoveGlobalWebsearch(); err != nil {
			slog.Warn("remove legacy websearch mcp config", "err", err)
		}
	}

	// memory_recall is registered per workspace when memory is enabled

	// Determine default provider with stable priority
	var defaultProvider provider.Provider
	priority := []string{"anthropic", "openai", "openrouter", "ollama"}
	for _, id := range priority {
		if p := registry.Get(id); p != nil {
			defaultProvider = p
			break
		}
	}
	if defaultProvider == nil {
		slog.Warn("no LLM provider configured; add a provider in settings or set API keys in environment")
		defaultProvider = provider.NewAnthropicProvider()
	} else {
		logLifecycle("默认 LLM 提供商", "provider", defaultProvider.ID())
	}

	s.registry = registry
	s.defaultProvider = defaultProvider

	// Load custom model preferences from global DB
	prefs, err := session.GetModelPreferences(s.globalDB)
	if err != nil {
		slog.Warn("failed to load model preferences", "err", err)
	} else {
		for _, p := range prefs {
			if p.IsCustom {
				s.registry.RegisterCustomModel(p.ID, p.ProviderID)
				slog.Info("registered custom model", "id", p.ID, "provider", p.ProviderID)
			}
		}
	}

	var mem *memory.Memory
	memCfg, err := session.GetMemoryConfig(globalDatabase)
	if err != nil {
		slog.Warn("failed to read memory config from DB", "err", err)
	} else if memCfg.Enabled {
		s.applyAgenticMemory(memCfg)
		if ws, wsErr := s.pool.Open(s.dir); wsErr == nil {
			mem = s.pool.Memory(ws)
		}
		logLifecycle("Agent 记忆已启用")
	}

	cgAgentCfg, err := session.GetCallGraphAgentConfig(globalDatabase)
	if err != nil {
		slog.Warn("failed to load callgraph agent config; defaulting to enabled", "err", err)
		cgAgentCfg = &session.CallGraphAgentConfig{Enabled: true}
	}

	s.loopRunner = &agent.LoopRunner{
		Bus:              s.bus,
		Registry:         registry,
		DefaultProvider:  defaultProvider,
		Tools:            toolRegistry,
		Dir:              s.dir,
		Memory:           mem,
		StoreFor:         s.storeForDir,
		NoteStoreFor:     s.noteStoreForDir,
		MemoryFor:        s.memoryForDir,
		ToolsFor:         s.toolsForDir,
		PlanStoreFor:     s.planStoreForDir,
		CallgraphStoreFor: s.callgraphStoreForDir,
		PlanSyncFor: func(dir string, p *plan.Plan) {
			s.syncPlanFile(p)
		},
		MCPFor: func(ctx context.Context, directory string) mcp.ToolProvider {
			if s.mcpManager == nil {
				return nil
			}
			return s.mcpManager.ClientFor(ctx, directory)
		},
		CallGraphEnabled: cgAgentCfg.Enabled,
	}

	r := s.routes()

	var listener net.Listener
	var listenDesc string

	switch s.listenType {
	case ListenSocket:
		s.socketPath = paths.SocketPath(s.dir)
		ln, err := listenUnixSocket(s.socketPath)
		if err != nil {
			return err
		}
		listener = ln
		listenDesc = "unix:" + s.socketPath
	default:
		tryPort := s.port
		for i := 0; i < 50; i++ {
			l, err := net.Listen("tcp", fmt.Sprintf(":%d", tryPort))
			if err == nil {
				listener = l
				s.port = tryPort
				break
			}
			if strings.Contains(err.Error(), "address already in use") {
				slog.Info("port in use, trying next", "port", tryPort)
				tryPort++
				continue
			}
			return fmt.Errorf("bind port: %w", err)
		}
		if listener == nil {
			return fmt.Errorf("no available port found (tried %d–%d)", s.port, tryPort-1)
		}
		listenDesc = fmt.Sprintf(":%d", s.port)
	}

	srv := &http.Server{
		Handler:      r,
		ReadTimeout:  0,
		WriteTimeout: 0,
		IdleTimeout:  120 * time.Second,
	}

	switch s.listenType {
	case ListenSocket:
		logLifecycle("MiniCode 已就绪", "listen", listenDesc, "dir", s.dir, "webRoot", s.webRootOrDefault())
	default:
		url := s.publicURL()
		logLifecycle("MiniCode 已就绪", "url", url, "listen", listenDesc, "dir", s.dir, "webRoot", s.webRootOrDefault())
		go openBrowser(url)
	}

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	logLifecycle("HTTP 服务运行中，按 Ctrl+C 停止")

	go func() {
		if err := srv.Serve(listener); err != nil && err != http.ErrServerClosed {
			slog.Error("server error", "err", err)
			quit <- syscall.SIGTERM
		}
	}()

	<-quit
	logLifecycle("收到退出信号，正在关闭 MiniCode…")

	if n := s.cancelAllRunningLoops(); n > 0 {
		logLifecycle("已取消运行中的 Agent 会话", "count", n)
	}

	// Graceful shutdown with timeout; force-close if connections linger (e.g. SSE).
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	logLifecycle("正在关闭 HTTP 服务…")
	if err := srv.Shutdown(ctx); err != nil {
		slog.Warn("graceful HTTP shutdown timed out, forcing close", "err", err)
		_ = srv.Close()
	}

	s.shutdownStep("正在关闭监听端口…", func() {
		if err := listener.Close(); err != nil {
			slog.Warn("close listener", "err", err)
		}
	})

	if s.listenType == ListenSocket && s.socketPath != "" {
		s.shutdownStep("正在移除 Unix Socket…", func() {
			if err := os.Remove(s.socketPath); err != nil && !os.IsNotExist(err) {
				slog.Warn("remove unix socket", "path", s.socketPath, "err", err)
			}
		})
	}

	if s.mcpManager != nil {
		s.shutdownStep("正在关闭 MCP 连接…", s.mcpManager.CloseAll)
	}

	if s.terminalMgr != nil {
		s.shutdownStep("正在关闭终端会话…", s.terminalMgr.CloseAll)
	}

	if s.pool != nil {
		s.shutdownStep("正在关闭工作区数据库…", s.pool.CloseAll)
	}

	if s.globalDB != nil {
		s.shutdownStep("正在关闭全局配置库…", func() {
			if err := s.globalDB.Close(); err != nil {
				slog.Warn("close global config database", "err", err)
			}
		})
	}

	logLifecycle("MiniCode 已停止")
	return nil
}

// loadProviderMap builds the set of available LLM providers from DB-stored
// credentials and environment variables (env takes precedence). It is used both
// at startup and by reloadProviders to apply credential changes without a
// restart. Requires s.globalDB to be initialized.
func (s *Server) loadProviderMap() map[string]provider.Provider {
	providers := make(map[string]provider.Provider)

	dbProviderCfgs, err := session.GetAllProviderConfigs(s.globalDB)
	if err != nil {
		slog.Warn("failed to load provider configs from DB", "err", err)
	}
	dbProviderMap := make(map[string]*session.ProviderConfig)
	for _, c := range dbProviderCfgs {
		dbProviderMap[c.ProviderID] = c
	}
	resolveKey := func(envKey, providerID string) string {
		if envKey != "" {
			return envKey
		}
		if c, ok := dbProviderMap[providerID]; ok {
			return c.APIKey
		}
		return ""
	}
	resolveBaseURL := func(envURL, providerID string) string {
		if envURL != "" {
			return envURL
		}
		if c, ok := dbProviderMap[providerID]; ok {
			return c.BaseURL
		}
		return ""
	}

	if key := resolveKey(os.Getenv("ANTHROPIC_API_KEY"), "anthropic"); key != "" {
		p, _ := provider.NewProviderWithConfig("anthropic", key, "")
		providers["anthropic"] = p
		slog.Info("registered anthropic provider")
	}
	if key := resolveKey(os.Getenv("OPENAI_API_KEY"), "openai"); key != "" {
		baseURL := resolveBaseURL(os.Getenv("OPENAI_BASE_URL"), "openai")
		p, _ := provider.NewProviderWithConfig("openai", key, baseURL)
		providers["openai"] = p
		slog.Info("registered openai provider")
	}
	if key := resolveKey(os.Getenv("OPENROUTER_API_KEY"), "openrouter"); key != "" {
		p, _ := provider.NewProviderWithConfig("openrouter", key, "")
		providers["openrouter"] = p
		slog.Info("registered openrouter provider")
	}
	ollamaKey := resolveKey(os.Getenv("OLLAMA_API_KEY"), "ollama")
	ollamaBaseURL := resolveBaseURL(os.Getenv("OLLAMA_BASE_URL"), "ollama")
	if ollamaKey != "" || ollamaBaseURL != "" {
		if ollamaBaseURL == "" {
			ollamaBaseURL = "http://localhost:11434/v1"
		}
		p, _ := provider.NewProviderWithConfig("ollama", ollamaKey, ollamaBaseURL)
		providers["ollama"] = p
		slog.Info("registered ollama provider", "base_url", ollamaBaseURL)
	}

	compatKey := resolveKey(os.Getenv("OPENAI_COMPAT_API_KEY"), "openai_compat")
	compatBaseURL := resolveBaseURL(os.Getenv("OPENAI_COMPAT_BASE_URL"), "openai_compat")
	if compatKey != "" || compatBaseURL != "" {
		p, _ := provider.NewProviderWithConfig("openai_compat", compatKey, compatBaseURL)
		providers["openai_compat"] = p
		slog.Info("registered openai_compat provider")
	}

	for _, cfg := range dbProviderCfgs {
		id := cfg.ProviderID
		if id == "openai_compat" {
			if _, ok := providers[id]; ok {
				continue
			}
			if strings.TrimSpace(cfg.BaseURL) == "" {
				continue
			}
			key := cfg.APIKey
			if envKey := os.Getenv("OPENAI_COMPAT_API_KEY"); envKey != "" {
				key = envKey
			}
			baseURL := cfg.BaseURL
			if envURL := os.Getenv("OPENAI_COMPAT_BASE_URL"); envURL != "" {
				baseURL = envURL
			}
			p, _ := provider.NewProviderWithConfig("openai_compat", key, baseURL)
			providers[id] = p
			slog.Info("registered openai_compat provider from DB")
			continue
		}
		if !provider.IsCustomProviderID(id) {
			continue
		}
		if strings.TrimSpace(cfg.BaseURL) == "" {
			continue
		}
		providerType := cfg.ProviderType
		if providerType == "" {
			providerType = "openai_compat"
		}
		p, _ := provider.NewCustomProvider(id, providerType, cfg.APIKey, cfg.BaseURL)
		providers[id] = p
		slog.Info("registered custom provider", "id", id, "type", providerType)
	}
	return providers
}

// reloadProviders rebuilds the provider registry from the current DB + env
// credentials and swaps it into the running server in place, so credential
// changes from the settings/onboarding UI take effect without a restart. The
// shared *provider.Registry pointer (held by the loop runner and handlers) is
// preserved, and custom-model routing survives the swap.
func (s *Server) reloadProviders() {
	s.registry.ReplaceProviders(s.loadProviderMap())
	slog.Info("reloaded provider registry", "providers", s.registry.List())
}

func (s *Server) providerConfigMap() map[string]*session.ProviderConfig {
	cfgs, err := session.GetAllProviderConfigs(s.globalDB)
	if err != nil {
		slog.Warn("failed to load provider configs", "err", err)
		return nil
	}
	m := make(map[string]*session.ProviderConfig, len(cfgs))
	for _, c := range cfgs {
		m[c.ProviderID] = c
	}
	return m
}

func embedModelName(p provider.Provider) string {
	if e, ok := p.(provider.Embedder); ok {
		return e.EmbedModel()
	}
	return ""
}

// applyAgenticMemory (re)initializes agentic memory from the given config.
// Memory databases are per-workspace under <project>/.minicode/memory.db.
func (s *Server) applyAgenticMemory(cfg *session.MemoryConfig) {
	if cfg == nil || !cfg.Enabled {
		if s.loopRunner != nil {
			s.loopRunner.Memory = nil
		}
		if s.pool != nil {
			s.pool.InvalidateMemory()
		}
		slog.Info("agentic memory disabled")
		return
	}

	embedP, err := provider.BuildEmbedder(cfg, s.providerConfigMap())
	if err != nil {
		slog.Warn("agentic memory disabled: embedder unavailable", "err", err)
		if s.loopRunner != nil {
			s.loopRunner.Memory = nil
		}
		if s.pool != nil {
			s.pool.InvalidateMemory()
		}
		return
	}
	_ = embedP

	if s.pool != nil {
		s.pool.InvalidateMemory()
	}
	if s.loopRunner != nil && s.dir != "" {
		if ws, err := s.pool.Open(s.dir); err == nil {
			s.loopRunner.Memory = s.pool.Memory(ws)
		}
	}
	slog.Info("agentic memory enabled",
		"embedProvider", cfg.EmbedProviderID,
		"embedModel", cfg.EmbedModel,
	)
}

func (s *Server) openWorkspaceMemory(dir string) (*memory.Memory, error) {
	cfg, err := session.GetMemoryConfig(s.globalDB)
	if err != nil || cfg == nil || !cfg.Enabled {
		return nil, nil
	}
	embedP, err := provider.BuildEmbedder(cfg, s.providerConfigMap())
	if err != nil {
		return nil, err
	}
	memStore, err := memory.Open(paths.MemoryDB(dir))
	if err != nil {
		return nil, err
	}
	mem := memory.New(memStore, &memory.GraphOpts{EmbedProvider: embedP})
	if s.registry != nil {
		if ws, err := s.pool.Open(dir); err == nil && ws.Tools != nil {
			ws.Tools.Register(tool.NewMemoryRecallTool(mem, s.registry))
		}
	}
	return mem, nil
}

func (s *Server) storeForDir(dir string) *session.Store {
	ws, err := s.workspace(dir)
	if err != nil {
		return nil
	}
	return ws.Store
}

func (s *Server) noteStoreForDir(dir string) *note.Store {
	ws, err := s.workspace(dir)
	if err != nil {
		return nil
	}
	return ws.NoteStore
}

func (s *Server) planStoreForDir(dir string) *plan.Store {
	ws, err := s.workspace(dir)
	if err != nil {
		return nil
	}
	return ws.PlanStore
}

func (s *Server) callgraphStoreForDir(dir string) *callgraph.Store {
	ws, err := s.workspace(dir)
	if err != nil {
		return nil
	}
	return ws.CallgraphStore
}

func (s *Server) memoryForDir(dir string) *memory.Memory {
	ws, err := s.workspace(dir)
	if err != nil {
		return nil
	}
	return s.pool.Memory(ws)
}

func (s *Server) toolsForDir(dir string) *tool.Registry {
	ws, err := s.workspace(dir)
	if err != nil {
		return nil
	}
	return ws.Tools
}

func (s *Server) memoryForRequest(r *http.Request) *memory.Memory {
	ws, err := s.workspaceForRequest(r)
	if err != nil {
		return nil
	}
	return s.pool.Memory(ws)
}

func (s *Server) webRootOrDefault() string {
	if s.webRoot != "" {
		return s.webRoot
	}
	return "/"
}

func (s *Server) publicURL() string {
	base := fmt.Sprintf("http://localhost:%d", s.port)
	if s.webRoot != "" {
		return base + s.webRoot
	}
	return base
}

func openBrowser(url string) {
	time.Sleep(500 * time.Millisecond)
	var cmd string
	var args []string
	switch {
	case fileExists("/usr/bin/open"):
		cmd, args = "open", []string{url}
	case fileExists("/usr/bin/xdg-open"):
		cmd, args = "xdg-open", []string{url}
	default:
		return
	}
	_ = exec.Command(cmd, args...).Start()
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// resolveDir returns the effective working directory for a request.
// It checks the "workspace" query parameter first, then the "directory"
// query parameter, and finally falls back to s.dir (the server's default).
// The returned path is normalized for the current OS (handles both
// forward/backward slashes, cleans redundant separators, resolves "."
// and "..").
func (s *Server) resolveDir(r *http.Request) string {
	if dir := strings.TrimSpace(r.Header.Get("X-MiniCode-Directory")); dir != "" {
		return NormalizePath(dir)
	}
	if dir := strings.TrimSpace(r.Header.Get("Workspace")); dir != "" {
		return NormalizePath(dir)
	}
	dir := r.URL.Query().Get("workspace")
	if dir == "" {
		dir = r.URL.Query().Get("directory")
	}
	if dir == "" {
		return s.dir
	}
	return NormalizePath(dir)
}

// NormalizePath normalizes a file path for cross-platform compatibility.
// On Windows, forward slashes are converted to backslashes and the path is
// cleaned. On Linux/macOS, only cleaning is applied. This ensures paths like
// "C:/Users/me/project" and "C:\\Users\\me\\project" are treated identically
// on Windows, while "/home/me/project" works correctly on Linux.
func NormalizePath(p string) string {
	// Convert to OS-native separators
	p = filepath.FromSlash(p)
	// Clean: resolve ".", "..", remove redundant separators
	p = filepath.Clean(p)
	return p
}

// ValidateDir checks that the given path exists and is a directory.
func ValidateDir(dir string) error {
	info, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("directory %q: %w", dir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("path %q is not a directory", dir)
	}
	return nil
}

// dirExists is a convenience wrapper that returns true when dir exists and is a directory.
func dirExists(dir string) bool {
	info, err := os.Stat(dir)
	return err == nil && info.IsDir()
}