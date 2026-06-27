package tool

import (
	"log/slog"
	"path/filepath"
)

// SyncCallGraphAfterWrite re-parses a mutated file into the call graph when sync is configured.
func SyncCallGraphAfterWrite(tctx Context, absPath string) {
	if tctx.SyncCallGraph == nil {
		return
	}
	rel := absPath
	if tctx.SessionDir != "" {
		if r, err := filepath.Rel(tctx.SessionDir, absPath); err == nil {
			rel = r
		}
	}
	rel = filepath.ToSlash(rel)
	if err := tctx.SyncCallGraph(rel); err != nil {
		slog.Warn("callgraph auto-sync failed", "file", rel, "err", err)
	}
}
