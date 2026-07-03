package cli

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/joho/godotenv"
	"github.com/prasenjeet-symon/minicode/internal/agent"
	"github.com/prasenjeet-symon/minicode/internal/bus"
	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/docindex"
	"github.com/prasenjeet-symon/minicode/internal/indexer"
	"github.com/prasenjeet-symon/minicode/internal/git"
	"github.com/prasenjeet-symon/minicode/internal/paths"
	"github.com/prasenjeet-symon/minicode/internal/provider"
	"github.com/prasenjeet-symon/minicode/internal/server"
	"github.com/prasenjeet-symon/minicode/internal/session"
	"github.com/prasenjeet-symon/minicode/internal/tool"
	"github.com/spf13/cobra"
)

var port int
var indexModel string
var dataDir string
var listenType string
var webRoot string
var socketPath string

var rootCmd = &cobra.Command{
	Use:   "minicode",
	Short: "MiniCode — agentic coding assistant with web UI",
	RunE: func(cmd *cobra.Command, args []string) error {
		return serve(cmd, args)
	},
}

var serveCmd = &cobra.Command{
	Use:   "serve",
	Short: "Start the MiniCode server",
	RunE:  serve,
}

var planCmd = &cobra.Command{
	Use:        "plan",
	Short:      "Start MiniCode (plan mode is now selected in the chat UI)",
	Deprecated: "use `minicode serve` and switch to Plan mode in the chat input",
	RunE: func(cmd *cobra.Command, args []string) error {
		slog.Warn("minicode plan is deprecated; use the Plan mode switch in the MiniCode chat box instead")
		return serveWithMode(cmd, args, server.ModeBuild)
	},
}

var indexCmd = &cobra.Command{
	Use:   "index",
	Short: "Scan workspace for text/code files and index them with semantic labels",
	RunE:  runIndex,
}

func init() {
	listenTypeUsage := "Listen type: tcp (default) or sockets (unix domain socket; see --socket-path)"
	webRootUsage := "Web UI and API base path prefix (e.g. /app/minicode → http://localhost:9595/app/minicode)"
	rootCmd.Flags().IntVarP(&port, "port", "p", 9595, "Port to listen on (ignored when --type=sockets)")
	rootCmd.Flags().StringVarP(&dataDir, "data-dir", "D", "", dataDirUsage)
	rootCmd.Flags().StringVar(&listenType, "type", "", listenTypeUsage)
	rootCmd.Flags().StringVar(&webRoot, "webroot", "", webRootUsage)
	rootCmd.Flags().StringVar(&socketPath, "socket-path", "", socketPathUsage)
	serveCmd.Flags().IntVarP(&port, "port", "p", 9595, "Port to listen on (ignored when --type=sockets)")
	serveCmd.Flags().StringVarP(&dataDir, "data-dir", "D", "", dataDirUsage)
	serveCmd.Flags().StringVar(&listenType, "type", "", listenTypeUsage)
	serveCmd.Flags().StringVar(&webRoot, "webroot", "", webRootUsage)
	serveCmd.Flags().StringVar(&socketPath, "socket-path", "", socketPathUsage)
	planCmd.Flags().IntVarP(&port, "port", "p", 9595, "Port to listen on (ignored when --type=sockets)")
	planCmd.Flags().StringVarP(&dataDir, "data-dir", "D", "", dataDirUsage)
	planCmd.Flags().StringVar(&listenType, "type", "", listenTypeUsage)
	planCmd.Flags().StringVar(&webRoot, "webroot", "", webRootUsage)
	planCmd.Flags().StringVar(&socketPath, "socket-path", "", socketPathUsage)
	indexCmd.Flags().StringVar(&indexModel, "model", "", "Model to use for the IndexAgent (default: provider default)")
	indexCmd.Flags().StringVarP(&dataDir, "data-dir", "D", "", dataDirUsage)
	rootCmd.AddCommand(serveCmd)
	rootCmd.AddCommand(planCmd)
	rootCmd.AddCommand(indexCmd)
}

func runIndex(cmd *cobra.Command, args []string) error {
	if err := initDataDir(); err != nil {
		return err
	}

	dir, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("get working directory: %w", err)
	}

	dbPath := paths.WorkspaceDB(dir)
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}
	if err := paths.EnsureStateDirs(dir); err != nil {
		return fmt.Errorf("create state dirs: %w", err)
	}
	if err := git.ProtectMinicodeState(dir); err != nil {
		return fmt.Errorf("protect minicode git state: %w", err)
	}

	database, err := db.Open(dbPath)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer database.Close()

	b := bus.New(256)
	sessionStore := session.NewStore(database)
	docindexStore := docindex.NewStore(database)

	// Register providers using the same priority logic as the server.
	registry := provider.NewRegistry()
	if key := os.Getenv("ANTHROPIC_API_KEY"); key != "" {
		p, _ := provider.NewProviderWithConfig("anthropic", key, "")
		registry.Register(p)
	}
	if key := os.Getenv("OPENAI_API_KEY"); key != "" {
		baseURL := os.Getenv("OPENAI_BASE_URL")
		p, _ := provider.NewProviderWithConfig("openai", key, baseURL)
		registry.Register(p)
	}
	if key := os.Getenv("OPENROUTER_API_KEY"); key != "" {
		p, _ := provider.NewProviderWithConfig("openrouter", key, "")
		registry.Register(p)
	}
	ollamaKey := os.Getenv("OLLAMA_API_KEY")
	ollamaBaseURL := os.Getenv("OLLAMA_BASE_URL")
	if ollamaKey != "" || ollamaBaseURL != "" || fileExists("/usr/local/bin/ollama") || fileExists("/opt/homebrew/bin/ollama") {
		p, _ := provider.NewProviderWithConfig("ollama", ollamaKey, ollamaBaseURL)
		registry.Register(p)
	}

	var defaultProvider provider.Provider
	priority := []string{"anthropic", "openai", "openrouter", "ollama"}
	for _, pid := range priority {
		if p := registry.Get(pid); p != nil {
			defaultProvider = p
			break
		}
	}
	if defaultProvider == nil {
		return fmt.Errorf("no LLM provider configured; set ANTHROPIC_API_KEY, OPENAI_API_KEY, OPENROUTER_API_KEY, or OLLAMA_API_KEY")
	}

	toolRegistry := tool.NewRegistry()
	toolRegistry.Register(tool.ReadTool{})
	toolRegistry.Register(tool.GlobTool{})
	toolRegistry.Register(tool.GrepTool{})
	toolRegistry.Register(tool.NewSubmitDocIndexTool(docindexStore))

	lr := &agent.LoopRunner{
		Store:           sessionStore,
		Bus:             b,
		Registry:        registry,
		DefaultProvider: defaultProvider,
		Tools:           toolRegistry,
		Dir:             dir,
		MaxSteps:        50,
	}

	idx := indexer.New(dir, docindexStore, lr)
	if indexModel != "" {
		idx = idx.WithModel(indexModel)
	}
	ctx := context.Background()
	if err := idx.Run(ctx); err != nil {
		return fmt.Errorf("indexing failed: %w", err)
	}

	fmt.Println("Indexing complete")
	return nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func setupLogging() {
	level := slog.LevelWarn
	levelStr := strings.ToLower(strings.TrimSpace(os.Getenv("MINICODE_LOG_LEVEL")))
	switch levelStr {
	case "debug":
		level = slog.LevelDebug
	case "info":
		level = slog.LevelInfo
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}

	format := strings.ToLower(strings.TrimSpace(os.Getenv("MINICODE_LOG_FORMAT")))
	var handler slog.Handler
	opts := &slog.HandlerOptions{Level: level, AddSource: level <= slog.LevelDebug}

	switch format {
	case "json":
		handler = slog.NewJSONHandler(os.Stdout, opts)
	default:
		handler = slog.NewTextHandler(os.Stdout, opts)
	}

	slog.SetDefault(slog.New(handler))

	slog.Info("logging initialized", "level", level, "format", format)
}

func serve(cmd *cobra.Command, args []string) error {
	return serveWithMode(cmd, args, server.ModeBuild)
}

func serveWithMode(cmd *cobra.Command, args []string, mode server.ServerMode) error {
	if err := initDataDir(); err != nil {
		return err
	}
	if err := initSocketPath(); err != nil {
		return err
	}

	dir, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("get working directory: %w", err)
	}

	lt := listenType
	if lt == "" {
		lt = os.Getenv("MINICODE_TYPE")
	}
	wr := webRoot
	if wr == "" {
		wr = os.Getenv("MINICODE_WEBROOT")
	}

	srv := server.New(server.Options{
		Port:       port,
		Dir:        dir,
		Mode:       mode,
		ListenType: lt,
		WebRoot:    wr,
	})
	return srv.Start()
}

func Execute() error {
	_ = godotenv.Load()
	setupLogging()
	return rootCmd.Execute()
}
