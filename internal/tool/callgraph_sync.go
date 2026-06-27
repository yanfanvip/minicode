package tool

import (
	"log/slog"
	"path/filepath"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
)

// SyncCallGraphAfterWrite re-parses a mutated file into the call graph when sync is configured.
func SyncCallGraphAfterWrite(tctx Context, absPath string) {
	if tctx.SyncCallGraph == nil {
		return
	}
	rel := relPathFromSession(tctx.SessionDir, absPath)
	if err := tctx.SyncCallGraph(rel); err != nil {
		slog.Warn("callgraph auto-sync failed", "file", rel, "err", err)
	}
}

// SyncCallGraphAfterBash syncs source files touched by a shell command.
func SyncCallGraphAfterBash(tctx Context, startedAt time.Time) {
	if tctx.SyncCallGraph == nil && tctx.SyncCallGraphBatch == nil {
		return
	}
	if tctx.SessionDir == "" {
		return
	}

	files, err := callgraph.ChangedSourceFiles(tctx.SessionDir, startedAt.Add(-time.Second))
	if err != nil {
		slog.Warn("callgraph: list changed files after bash", "err", err)
		return
	}
	if len(files) == 0 {
		return
	}

	if tctx.SyncCallGraphBatch != nil {
		if err := tctx.SyncCallGraphBatch(files); err != nil {
			slog.Warn("callgraph batch sync after bash failed", "count", len(files), "err", err)
		}
		return
	}

	for _, rel := range files {
		if err := tctx.SyncCallGraph(rel); err != nil {
			slog.Warn("callgraph auto-sync after bash failed", "file", rel, "err", err)
		}
	}
}

func relPathFromSession(sessionDir, absPath string) string {
	rel := absPath
	if sessionDir != "" {
		if r, err := filepath.Rel(sessionDir, absPath); err == nil {
			rel = r
		}
	}
	return filepath.ToSlash(rel)
}
