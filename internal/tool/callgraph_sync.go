package tool

import (
	"log/slog"
	"path/filepath"
	"sync"
	"time"
)

// syncQueue coalesces rapid-fire sync requests from edit/write into a single
// background goroutine. Without this, N concurrent edits would spawn N
// goroutines each running NumCPU/2 tree-sitter workers — saturating the CPU.
//
// The queue deduplicates by path: if the same file is enqueued multiple times
// before the drain runs, it is synced only once. The drain waits a short
// debounce window (100ms) to collect batches from rapid sequential edits.
//
// After draining, synced paths are recorded in recentlySynced so that the
// FsNotifyWatcher can skip them — preventing the same file from being synced
// twice (once by the tool inline path, once by fsnotify).
type syncQueue struct {
	mu       sync.Mutex
	pending  map[string]struct{}
	draining bool
	syncFn   func(relPath string) error

	// recentlySynced tracks paths synced by the tool inline path so that
	// FsNotifyWatcher can skip them. Entries expire after a grace window.
	recentlySynced map[string]time.Time
}

var globalSyncQueue = &syncQueue{
	pending:        make(map[string]struct{}),
	recentlySynced: make(map[string]time.Time),
}

// recentGrace is how long a path remains in recentlySynced after being synced
// by the inline path. This covers the typical 500ms debounce window of
// FsNotifyWatcher plus some slack.
const recentGrace = 2 * time.Second

// enqueue adds a path to the pending set and kicks off a drain goroutine if
// one is not already running.
func (q *syncQueue) enqueue(rel string, syncFn func(string) error) {
	q.mu.Lock()
	q.pending[rel] = struct{}{}
	shouldStart := !q.draining
	q.draining = true
	q.syncFn = syncFn
	q.mu.Unlock()

	if shouldStart {
		go q.drain()
	}
}

func (q *syncQueue) drain() {
	// Protect the drain goroutine from panics in sync callbacks.
	defer func() {
		if r := recover(); r != nil {
			slog.Error("syncQueue drain panicked", "recover", r)
			q.mu.Lock()
			q.draining = false
			q.mu.Unlock()
		}
	}()

	// Debounce: wait briefly for more edits to accumulate.
	time.Sleep(100 * time.Millisecond)

	for {
		q.mu.Lock()
		if len(q.pending) == 0 {
			q.draining = false
			q.mu.Unlock()
			return
		}
		// Snapshot and clear.
		batch := make([]string, 0, len(q.pending))
		for p := range q.pending {
			batch = append(batch, p)
		}
		q.pending = make(map[string]struct{})
		syncFn := q.syncFn
		q.mu.Unlock()

		now := time.Now()
		for _, rel := range batch {
			if err := syncFn(rel); err != nil {
				slog.Warn("callgraph auto-sync failed", "file", rel, "err", err)
			}
			// Record as recently synced so FsNotifyWatcher skips it.
			q.mu.Lock()
			q.recentlySynced[rel] = now
			q.mu.Unlock()
		}
		// Prune stale entries to prevent unbounded growth.
		q.pruneRecent()
	}
}

// pruneRecent removes expired entries from recentlySynced.
func (q *syncQueue) pruneRecent() {
	q.mu.Lock()
	defer q.mu.Unlock()
	now := time.Now()
	for rel, t := range q.recentlySynced {
		if now.Sub(t) >= recentGrace {
			delete(q.recentlySynced, rel)
		}
	}
}

// SyncCallGraphAfterWrite re-parses a mutated file into the call graph when sync
// is configured. Requests are coalesced through a global queue so that rapid
// sequential edits (common with multi-file tool calls) produce at most one
// concurrent sync goroutine instead of one per edit.
func SyncCallGraphAfterWrite(tctx Context, absPath string) {
	if tctx.SyncCallGraph == nil {
		return
	}
	rel := relPathFromSession(tctx.SessionDir, absPath)
	globalSyncQueue.enqueue(rel, tctx.SyncCallGraph)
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
