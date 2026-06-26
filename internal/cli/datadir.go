package cli

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/prasenjeet-symon/minicode/internal/paths"
)

const defaultGlobalDirName = ".global"

// dataDirUsage describes the --data-dir flag for CLI help text.
const dataDirUsage = "Global data directory for settings, MCP, and caches (default: <cwd>/.global)"

// initDataDir applies --data-dir / MINICODE_DATA_DIR (default: <cwd>/.global).
func initDataDir() error {
	dir := dataDir
	if dir == "" {
		dir = os.Getenv("MINICODE_DATA_DIR")
	}
	if dir == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return fmt.Errorf("resolve working directory: %w", err)
		}
		dir = filepath.Join(cwd, defaultGlobalDirName)
	}

	abs, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("resolve data dir: %w", err)
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}
	paths.SetDataDir(abs)
	slog.Info("using global data directory", "path", abs)
	return nil
}
