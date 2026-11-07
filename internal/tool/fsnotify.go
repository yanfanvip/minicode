package tool

import (
	"context"
	"io/fs"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/prasenjeet-symon/minicode/internal/callgraph"
)

// watcherSkipDirs are directories that are large, generated, or otherwise of no
// value to a symbol index. Mirroring callgraph.scanner skipDirs (unexported).
var watcherSkipDirs = map[string]struct{}{
	"node_modules": {}, "vendor": {}, ".git": {}, "dist": {}, "build": {},
	"out": {}, "target": {}, "__pycache__": {}, ".venv": {}, "venv": {},
	"env": {}, "coverage": {}, ".next": {}, ".nuxt": {}, ".cache": {}, ".minicode": {},
	"tmp": {}, "temp": {}, "logs": {},
}

// FsNotifyWatcher watches source files in the project directory and
// automatically syncs the call graph when external changes are detected.
//
// This covers the gap where a user edits files outside the Agent session
// (e.g. another editor, terminal, or git operation). The watcher debounces
// events within a 500ms window to avoid redundant re-parses.
type FsNotifyWatcher struct {
	watcher    *fsnotify.Watcher
	syncBatch  func([]string) error
	debounce   *time.Timer
	done       chan struct{}
	mu         sync.Mutex
	pending    map[string]struct{}
	projectDir string // root directory for converting abs→rel paths
}

// NewFsNotifyWatcher creates a file system watcher for the given project directory.
// syncBatch is the function to call for batch-syncing changed files (typically
// SyncCallGraphBatch from the tool Context).
//
// It skips directories like node_modules/, .git/, vendor/ and non-source files.
func NewFsNotifyWatcher(projectDir string, syncBatch func([]string) error) (*FsNotifyWatcher, error) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}

	fw := &FsNotifyWatcher{
		watcher:    w,
		syncBatch:  syncBatch,
		debounce:   time.NewTimer(500 * time.Millisecond),
		done:       make(chan struct{}),
		pending:    make(map[string]struct{}),
		projectDir: projectDir,
	}

	// Walk the project directory and add all source directories to the watch list.
	if err := fw.addDirs(projectDir); err != nil {
		w.Close()
		return nil, err
	}

	slog.Debug("fsnotify watcher started", "dir", projectDir)
	return fw, nil
}

// Run starts the event loop. It blocks until the context is cancelled or Close is called.
func (fw *FsNotifyWatcher) Run(ctx context.Context) {
	// Drain the initial debounce timer state so it doesn't fire immediately.
	if !fw.debounce.Stop() {
		select {
		case <-fw.debounce.C:
		default:
		}
	}

	for {
		select {
		case <-ctx.Done():
			fw.Close()
			return

		case <-fw.done:
			return

		case event, ok := <-fw.watcher.Events:
			if !ok {
				return
			}
			fw.handleEvent(event)

		case err, ok := <-fw.watcher.Errors:
			if !ok {
				return
			}
			slog.Warn("fsnotify watcher error", "err", err)

		case <-fw.debounce.C:
			fw.flush()
		}
	}
}

// Close shuts down the watcher and releases resources.
func (fw *FsNotifyWatcher) Close() {
	select {
	case <-fw.done:
		// Already closed.
	default:
		close(fw.done)
	}
	fw.debounce.Stop()
	fw.watcher.Close()
}

// maxPendingFiles caps the number of files queued in the debounce buffer.
// When a git checkout touches thousands of files, we stop accumulating
// individual paths and instead trigger an immediate full flush.
const maxPendingFiles = 500

// handleEvent processes a single file system event.
func (fw *FsNotifyWatcher) handleEvent(event fsnotify.Event) {
	// Only care about Create, Write, and Remove events.
	if event.Op&(fsnotify.Create|fsnotify.Write|fsnotify.Remove) == 0 {
		return
	}

	// Skip non-source files.
	absPath := event.Name
	if !callgraph.IsSourceFile(absPath) {
		return
	}

	fw.mu.Lock()
	fw.pending[absPath] = struct{}{}
	overflow := len(fw.pending) >= maxPendingFiles
	fw.mu.Unlock()

	// Reset the debounce timer: coalesce events within the window.
	fw.debounce.Stop()
	fw.debounce.Reset(500 * time.Millisecond)

	// If the buffer is overflowing (e.g. large git checkout), flush immediately
	// rather than accumulating more paths in memory.
	if overflow {
		fw.flush()
	}
}

// flush synchronises all pending files. Paths that were recently synced by the
// inline tool path (SyncCallGraphAfterWrite) are skipped to prevent double-sync.
func (fw *FsNotifyWatcher) flush() {
	fw.mu.Lock()
	if len(fw.pending) == 0 {
		fw.mu.Unlock()
		return
	}
	pending := make([]string, 0, len(fw.pending))
	for p := range fw.pending {
		pending = append(pending, p)
	}
	fw.pending = make(map[string]struct{})
	fw.mu.Unlock()

	if fw.syncBatch == nil {
		return
	}

	// Filter out paths that the inline tool path already synced.
	filtered := pending[:0]
	for _, absPath := range pending {
		rel := absPath
		if fw.projectDir != "" {
			if r, err := filepath.Rel(fw.projectDir, absPath); err == nil {
				rel = filepath.ToSlash(r)
			}
		}
		if globalSyncQueue.isRecentlySynced(rel) {
			slog.Debug("fsnotify: skipping recently-synced file", "file", rel)
			continue
		}
		filtered = append(filtered, absPath)
	}

	if len(filtered) == 0 {
		return
	}

	// Protect against panics in the sync callback to avoid killing the watcher goroutine.
	func() {
		defer func() {
			if r := recover(); r != nil {
				slog.Error("fsnotify: syncBatch panicked", "count", len(filtered), "recover", r)
			}
		}()
		if err := fw.syncBatch(filtered); err != nil {
			slog.Warn("fsnotify: batch sync failed", "count", len(filtered), "err", err)
		} else if len(filtered) > 0 {
			slog.Debug("fsnotify: synced files", "count", len(filtered))
		}
	}()
}

// addDirs recursively adds all source directories under root to the watch list.
// It skips known non-source directories (node_modules, .git, vendor, etc.).
func (fw *FsNotifyWatcher) addDirs(root string) error {
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			// Ignore permission errors on individual directories.
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		base := filepath.Base(path)
		// Skip directories that are known to be large and irrelevant.
		if _, skip := watcherSkipDirs[base]; skip {
			return filepath.SkipDir
		}
		// Skip hidden directories.
		if strings.HasPrefix(base, ".") && path != root {
			return filepath.SkipDir
		}
		return fw.watcher.Add(path)
	})
}
