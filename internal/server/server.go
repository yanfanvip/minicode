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
	"github.com/prasenjeet-symon/minicode/internal/docindex"
	"github.com/prasenjeet-symon/minicode/internal/git"
	"github.com/prasenjeet-symon/minicode/internal/indexer"
	"github.com/prasenjeet-symon/minicode/internal/mcp"
	"github.com/prasenjeet-symon/minicode/internal/memory"
	"github.com/prasenjeet-symon/minicode/internal/note"
	"github.com/prasenjeet-symon/minicode/internal/paths"
	"github.com/prasenjeet-symon/minicode/internal/plan"
	"github.com/prasenjeet-symon/minicode/internal/provider"
	"github.com/prasenjeet-symon/minicode/internal/search"
	"github.com/prasenjeet-symon/minicode/internal/session"
	"github.com/prasenjeet-symon/minicode/internal/task"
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
	db         *db.DB
	globalDB   *db.DB // shared config DB (default ~/.minicode/config.db, or <data-dir>/config.db)
	bus        *bus.Bus
	store      *session.Store
	planStore  *plan.Store
	taskStore      *task.Store
	noteStore      *note.Store
	callgraphStore *callgraph.Store
	docindexStore  *docindex.Store
	registry   *provider.Registry
	defaultProvider provider.Provider
	loopRunner *agent.LoopRunner
	mcpClient  *mcp.Client
	mcpCfg     mcp.ServerConfig
	mem        *memory.Memory

	// Search bridge (optional — enabled via MINICODE_SEARCH_ENABLED=true)
	searchBridge *search.BridgeProcess

	// Track running agent loops so they can be cancelled on abort
	mu           sync.Mutex
	running      map[session.SessionID]context.CancelFunc
	runningToken map[session.SessionID]uint64 // prevents goroutine from deleting a newer cancel
	nextToken    uint64

	// Track the active call graph build session (protected by mu)
	cgBuildSessID session.SessionID

	// gitMu serializes all repo-level git operations (worktree add/remove/prune,
	// branch creation) to prevent concurrent writes from corrupting .git metadata.
	gitMu sync.Mutex

	// docindexMu protects docindexRunning.
	docindexMu       sync.Mutex
	docindexRunning  bool
	indexerProgress  *indexer.ProgressTracker // nil when not indexing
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
	dbPath := paths.WorkspaceDB(s.dir)
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}
	if err := paths.EnsureStateDirs(s.dir); err != nil {
		return fmt.Errorf("create state dirs: %w", err)
	}

	database, err := db.Open(dbPath)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	s.db = database

	globalDBPath := paths.GlobalConfigDB()
	if err := os.MkdirAll(filepath.Dir(globalDBPath), 0o755); err != nil {
		return fmt.Errorf("create global config dir: %w", err)
	}
	globalDatabase, err := db.Open(globalDBPath)
	if err != nil {
		return fmt.Errorf("open global config database: %w", err)
	}
	s.globalDB = globalDatabase

	s.bus = bus.New(256)
	s.store = session.NewStore(database)
	s.planStore = plan.NewStore(database)
	s.taskStore = task.NewStore(database)
	s.noteStore = note.NewStore(database)
	s.callgraphStore = callgraph.NewStore(database)
	s.docindexStore = docindex.NewStore(database)

	// Recover notes stuck in "generating" status from a previous server crash.
	if stuck, err := s.noteStore.RecoverStuckNotes(); err != nil {
		slog.Warn("recover stuck notes", "err", err)
	} else if len(stuck) > 0 {
		slog.Info("recovered stuck notes", "count", len(stuck))
	}

	// Recover tasks that were in_progress when the server last stopped.
	failedTasks, err := s.taskStore.FailStuckTasks()
	if err != nil {
		slog.Warn("recover stuck tasks", "err", err)
	} else if len(failedTasks) > 0 {
		slog.Info("marked stuck tasks as failed", "count", len(failedTasks))
		// Clean up orphaned worktrees from crashed tasks
		for _, t := range failedTasks {
			if t.BranchName != "" {
				s.gitMu.Lock()
				if err := git.RemoveTaskWorktree(s.dir, t.BranchName); err != nil {
					slog.Warn("cleanup orphaned worktree", "task", t.ID, "branch", t.BranchName, "err", err)
				}
				s.gitMu.Unlock()
			}
		}
	}

	// Initialize provider registry from DB-stored credentials + environment
	// variables (env takes precedence). Built here at startup and rebuilt in
	// place by reloadProviders() when credentials change at runtime.
	registry := provider.NewRegistry()
	for _, p := range s.loadProviderMap() {
		registry.Register(p)
	}

	// Initialize tools
	toolRegistry := tool.NewRegistry()
	toolRegistry.Register(tool.BashTool{})
	toolRegistry.Register(tool.ReadTool{})
	toolRegistry.Register(tool.WriteTool{})
	toolRegistry.Register(tool.EditTool{})
	toolRegistry.Register(tool.GlobTool{})
	toolRegistry.Register(tool.GrepTool{})
	toolRegistry.Register(tool.BreakdownTool{})
	toolRegistry.Register(tool.NewCallGraphTool(s.callgraphStore))
	toolRegistry.Register(tool.NewSubmitDocIndexTool(s.docindexStore))
	toolRegistry.Register(tool.ReadPdfPageTool{})
	toolRegistry.Register(tool.NewPdfIndexTool(s.docindexStore))
	toolRegistry.Register(tool.NewProjectIndexTool(s.docindexStore))
	toolRegistry.Register(tool.LatexToPdfTool{})

	// Search bridge — opt-in via MINICODE_SEARCH_ENABLED=true env var OR the settings UI.
	// Must be started before loopRunner is built so RunSearchSession can be wired in.
	searchEnabledEnv := strings.EqualFold(os.Getenv("MINICODE_SEARCH_ENABLED"), "true")
	searchEnabledDB := false
	if dbSearchCfg, err := session.GetSearchConfig(globalDatabase); err != nil {
		slog.Warn("failed to read search config from DB", "err", err)
	} else {
		searchEnabledDB = dbSearchCfg.Enabled
	}
	if searchEnabledEnv || searchEnabledDB {
		cfg := search.ConfigFromEnv()
		// DB config takes precedence for UseRealProfile over env var when DB is the source of truth.
		if searchEnabledDB {
			if dbSearchCfg, err := session.GetSearchConfig(globalDatabase); err == nil {
				cfg.UseRealProfile = cfg.UseRealProfile || dbSearchCfg.UseRealProfile
			}
		}
		bridgeDir := os.Getenv("MINICODE_SEARCH_BRIDGE_DIR") // empty → auto-detect from binary
		proc, err := search.StartBridge(context.Background(), cfg, bridgeDir)
		if err != nil {
			slog.Warn("search bridge unavailable; search tools disabled", "err", err)
		} else {
			s.searchBridge = proc
			client := proc.Client()
			toolRegistry.Register(tool.WebSearchTool{Bridge: client})
			toolRegistry.Register(tool.FetchPageTool{Bridge: client})
			slog.Info("search bridge started; web_search and fetch_page tools registered")
		}
	}

	// memory_recall will be registered below after mem is initialized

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
		slog.Warn("no LLM provider configured; set ANTHROPIC_API_KEY, OPENAI_API_KEY, OPENROUTER_API_KEY, OLLAMA_API_KEY, or install Ollama")
		defaultProvider = provider.NewAnthropicProvider()
	}

	s.registry = registry
	s.defaultProvider = defaultProvider

	// Load custom model preferences from DB
	prefs, err := session.GetModelPreferences(s.db)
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
		mem = s.mem
		if mem != nil {
			toolRegistry.Register(tool.NewMemoryRecallTool(mem, registry))
		}
	}

	// Initialize MCP client (for tool exposure, unrelated to agentic memory
	if strings.EqualFold(os.Getenv("MINICODE_MCP_ENABLED"), "true") {
		cfg := mcp.ConfigFromEnv()
		s.mcpCfg = cfg
		mcpClient, err := mcp.NewClient(context.Background(), cfg)
		if err != nil {
			slog.Warn("failed to connect to MCP server, MCP tools unavailable", "err", err)
		} else {
			s.mcpClient = mcpClient
		}
	}

	cgAgentCfg, err := session.GetCallGraphAgentConfig(globalDatabase)
	if err != nil {
		slog.Warn("failed to load callgraph agent config; defaulting to enabled", "err", err)
		cgAgentCfg = &session.CallGraphAgentConfig{Enabled: true}
	}

	s.loopRunner = &agent.LoopRunner{
		Store:            s.store,
		Bus:              s.bus,
		Registry:         registry,
		DefaultProvider:  defaultProvider,
		Tools:            toolRegistry,
		Dir:              s.dir,
		Memory:           mem,
		MCP:              s.mcpClient,
		NoteStore:        s.noteStore,
		CallGraphEnabled: cgAgentCfg.Enabled,
	}

	// Register deep_search after loopRunner is built (needs RunSearchSession).
	if s.searchBridge != nil {
		toolRegistry.Register(tool.DeepSearchTool{Run: s.loopRunner.RunSearchSession})
		slog.Info("deep_search tool registered")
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
		slog.Info("starting MiniCode server", "listen", listenDesc, "dir", s.dir, "webRoot", s.webRootOrDefault())
	default:
		url := s.publicURL()
		slog.Info("starting MiniCode server", "addr", listenDesc, "dir", s.dir, "webRoot", s.webRootOrDefault())
		go openBrowser(url)
	}

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		if err := srv.Serve(listener); err != nil && err != http.ErrServerClosed {
			slog.Error("server error", "err", err)
			quit <- syscall.SIGTERM
		}
	}()

	<-quit
	slog.Info("shutting down server...")

	// Graceful shutdown with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Shutdown HTTP server (closes all connections and releases port)
	if err := srv.Shutdown(ctx); err != nil {
		slog.Warn("server shutdown error", "err", err)
	}

	// Close listener explicitly
	if err := listener.Close(); err != nil {
		slog.Warn("close listener", "err", err)
	}

	// Remove unix socket file on shutdown.
	if s.listenType == ListenSocket && s.socketPath != "" {
		if err := os.Remove(s.socketPath); err != nil && !os.IsNotExist(err) {
			slog.Warn("remove unix socket", "path", s.socketPath, "err", err)
		}
	}

	// Close MCP client
	if s.mcpClient != nil {
		if err := s.mcpClient.Close(); err != nil {
			slog.Warn("close mcp client", "err", err)
		}
	}

	// Stop search bridge
	if s.searchBridge != nil {
		s.searchBridge.Stop()
	}

	// Close memory store
	if s.mem != nil {
		if err := s.mem.Store.Close(); err != nil {
			slog.Warn("close memory store", "err", err)
		}
	}

	// Close database
	if s.db != nil {
		if err := s.db.Close(); err != nil {
			slog.Warn("close database", "err", err)
		}
	}
	if s.globalDB != nil {
		if err := s.globalDB.Close(); err != nil {
			slog.Warn("close global config database", "err", err)
		}
	}

	slog.Info("server stopped, port released")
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
	if ollamaKey != "" || ollamaBaseURL != "" || ollamaInstalled() {
		if ollamaKey != "" && ollamaBaseURL == "" {
			slog.Warn("Ollama API key is set but no base URL configured; using http://localhost:11434/v1")
		}
		p, _ := provider.NewProviderWithConfig("ollama", ollamaKey, ollamaBaseURL)
		providers["ollama"] = p
		slog.Info("registered ollama provider")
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
		p, _ := provider.NewProviderWithConfig(id, cfg.APIKey, cfg.BaseURL)
		providers[id] = p
		slog.Info("registered custom provider", "id", id)
	}
	return providers
}

func ollamaInstalled() bool {
	if fileExists("/usr/local/bin/ollama") || fileExists("/opt/homebrew/bin/ollama") {
		return true
	}
	_, err := exec.LookPath("ollama")
	return err == nil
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
// When disabled, memory and the loop runner reference are cleared.
func (s *Server) applyAgenticMemory(cfg *session.MemoryConfig) {
	if cfg == nil || !cfg.Enabled {
		s.mem = nil
		if s.loopRunner != nil {
			s.loopRunner.Memory = nil
		}
		slog.Info("agentic memory disabled")
		return
	}

	embedP, err := provider.BuildEmbedder(cfg, s.providerConfigMap())
	if err != nil {
		slog.Warn("agentic memory disabled: embedder unavailable", "err", err)
		s.mem = nil
		if s.loopRunner != nil {
			s.loopRunner.Memory = nil
		}
		return
	}

	memStore, err := memory.Open(paths.MemoryDB())
	if err != nil {
		slog.Warn("agentic memory disabled: store unavailable", "err", err)
		s.mem = nil
		if s.loopRunner != nil {
			s.loopRunner.Memory = nil
		}
		return
	}

	mem := memory.New(memStore, &memory.GraphOpts{EmbedProvider: embedP})
	s.mem = mem
	if s.loopRunner != nil {
		s.loopRunner.Memory = mem
		if s.loopRunner.Tools != nil && s.registry != nil {
			s.loopRunner.Tools.Register(tool.NewMemoryRecallTool(mem, s.registry))
		}
	}
	slog.Info("agentic memory enabled",
		"embedProvider", embedP.ID(),
		"embedModel", embedModelName(embedP),
	)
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