package tool

import (
	"log/slog"
	"path/filepath"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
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
// A shell command can do anything — edit, generate, delete, check out a branch — so
// the files it touched have to be discovered rather than declared.
// The sync runs asynchronously to avoid blocking tool return.
func SyncCallGraphAfterBash(tctx Context, startedAt time.Time) {
	if tctx.SessionDir == "" {
		return
	}

	go func() {
		// Preferred: let the index compare itself against the tree. It reports exactly
		// what is stale, including files the command deleted and changes it committed —
		// neither of which shows up in git's working-tree diff.
		if tctx.SyncCallGraphChanged != nil {
			n, err := tctx.SyncCallGraphChanged()
			if err != nil {
				slog.Warn("callgraph sync after bash failed", "err", err)
				return
			}
			if n > 0 {
				slog.Debug("callgraph synced after bash", "files", n)
			}
			return
		}

		if tctx.SyncCallGraph == nil && tctx.SyncCallGraphBatch == nil {
			return
		}

		// Legacy callgraph store with no semantic index: fall back to asking git, or to
		// an mtime scan since the command started.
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
	}()
}

func relPathFromSession(sessionDir, absPath string) string {	rel := absPath
	if sessionDir != "" {
		if r, err := filepath.Rel(sessionDir, absPath); err == nil {
			rel = r
		}
	}
	return filepath.ToSlash(rel)
}
