package tool

import (
	"log/slog"
	"path/filepath"
	"time"
)

// SyncCallGraphAfterWrite re-parses a mutated file into the call graph when sync is configured.
// The sync runs asynchronously to avoid blocking tool return.
func SyncCallGraphAfterWrite(tctx Context, absPath string) {
	if tctx.SyncCallGraph == nil {
		return
	}
	rel := relPathFromSession(tctx.SessionDir, absPath)
	go func() {
		if err := tctx.SyncCallGraph(rel); err != nil {
			slog.Warn("callgraph auto-sync failed", "file", rel, "err", err)
		}
	}()
}

// SyncCallGraphAfterBash syncs source files touched by a shell command.
//
// Deprecated: bash 工具不再调用全量 callgraph sync，此函数保留供其他调用方使用。
func SyncCallGraphAfterBash(_ Context, _ time.Time) {}

func relPathFromSession(sessionDir, absPath string) string {	rel := absPath
	if sessionDir != "" {
		if r, err := filepath.Rel(sessionDir, absPath); err == nil {
			rel = r
		}
	}
	return filepath.ToSlash(rel)
}
