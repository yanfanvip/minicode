package cli

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/prasenjeet-symon/minicode/internal/paths"
)

const socketPathUsage = "Unix socket file path (only with --type=sockets; default: <data-dir>/minicode.sock)"

// initSocketPath applies --socket-path / MINICODE_SOCKET_PATH.
func initSocketPath() error {
	path := socketPath
	if path == "" {
		path = os.Getenv("MINICODE_SOCKET_PATH")
	}
	if path == "" {
		return nil
	}

	abs, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("resolve socket path: %w", err)
	}
	paths.SetSocketPath(abs)
	slog.Info("using unix socket path", "path", abs)
	return nil
}
