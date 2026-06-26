package cli

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/prasenjeet-symon/minicode/internal/paths"
)

// initDataDir applies --data-dir / MINICODE_DATA_DIR and prepares the directory tree.
func initDataDir() error {
	dir := dataDir
	if dir == "" {
		dir = os.Getenv("MINICODE_DATA_DIR")
	}
	if dir == "" {
		paths.SetDataDir("")
		return nil
	}

	abs, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("resolve data dir: %w", err)
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}
	paths.SetDataDir(abs)
	slog.Info("using unified data directory", "path", abs)
	return nil
}
