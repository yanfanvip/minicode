package cli

import (
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/joho/godotenv"
	"github.com/prasenjeet-symon/minicode/internal/provider"
	"github.com/prasenjeet-symon/minicode/internal/server"
	"github.com/spf13/cobra"
)

var (
	port        int
	dataDir     string
	listenType  string
	webRoot     string
	socketPath  string
	showVersion bool
)

// version is set from main.version via SetVersion (a hardcoded source
// constant kept in sync with fn-apps/manifest by source/build.sh).
// SetVersion is called from main.go to pass the value to this package.
var version = "dev"

func SetVersion(v string) {
	version = v
	// OpenCode 端点要求客户端自定义 User-Agent（非通用 SDK/HTTP 库标识），
	// 启动时把版本注入 provider 层的 UA。
	provider.SetUserAgent("minicode/" + v)
}

var rootCmd = &cobra.Command{
	Use:   "minicode",
	Short: "MiniCode — agentic coding assistant with web UI",
	Long:  "Start the MiniCode web server. All agent, plan, task, and indexing workflows run through the Web UI.",
	RunE: func(cmd *cobra.Command, args []string) error {
		return serve(cmd, args)
	},
}

var serveCmd = &cobra.Command{
	Use:   "serve",
	Short: "Start the MiniCode server",
	RunE:  serve,
}

func init() {
	listenTypeUsage := "Listen type: tcp (default) or sockets (unix domain socket; see --socket-path)"
	webRootUsage := "Web UI and API base path prefix (e.g. /app/minicode → http://localhost:9595/app/minicode)"
	rootCmd.Flags().IntVarP(&port, "port", "p", 9595, "Port to listen on (ignored when --type=sockets)")
	rootCmd.Flags().StringVarP(&dataDir, "data-dir", "D", "", dataDirUsage)
	rootCmd.Flags().StringVar(&listenType, "type", "", listenTypeUsage)
	rootCmd.Flags().StringVar(&webRoot, "webroot", "", webRootUsage)
	rootCmd.Flags().StringVar(&socketPath, "socket-path", "", socketPathUsage)
	rootCmd.Flags().BoolVarP(&showVersion, "version", "v", false, "Print version and exit")
	serveCmd.Flags().IntVarP(&port, "port", "p", 9595, "Port to listen on (ignored when --type=sockets)")
	serveCmd.Flags().StringVarP(&dataDir, "data-dir", "D", "", dataDirUsage)
	serveCmd.Flags().StringVar(&listenType, "type", "", listenTypeUsage)
	serveCmd.Flags().StringVar(&webRoot, "webroot", "", webRootUsage)
	serveCmd.Flags().StringVar(&socketPath, "socket-path", "", socketPathUsage)
	rootCmd.AddCommand(serveCmd)
	rootCmd.PersistentPreRun = func(cmd *cobra.Command, args []string) {
		if showVersion {
			fmt.Println(version)
			os.Exit(0)
		}
	}
}

func setupLogging() {
	level := slog.LevelInfo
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
		Version:    version,
	})
	return srv.Start()
}

func Execute() error {
	_ = godotenv.Load()

	// GC tuning is now handled exclusively in main.go, respecting the
	// GOGC and GOMEMLIMIT environment variables.

	setupLogging()
	return rootCmd.Execute()
}
