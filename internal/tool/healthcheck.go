package tool

import (
	"context"
	"log/slog"
	"time"
)

// CallGraphHealthCheck periodically checks whether the call graph index is stale
// and syncs automatically when changes are detected.
//
// This is the third layer of the sync architecture: it catches changes that
// the fsnotify watcher or tool-inline sync may have missed (e.g. sync failures,
// batch operations that went unnoticed, or files modified before the watcher
// started).
type CallGraphHealthCheck struct {
	checkChanged func() (int, error)
	interval     time.Duration
	done         chan struct{}
}

// NewCallGraphHealthCheck creates a health check that runs every defaultInterval
// (5 minutes). checkChanged is typically SyncCallGraphChanged from the tool Context.
func NewCallGraphHealthCheck(checkChanged func() (int, error)) *CallGraphHealthCheck {
	return &CallGraphHealthCheck{
		checkChanged: checkChanged,
		interval:     5 * time.Minute,
		done:         make(chan struct{}),
	}
}

// NewCallGraphHealthCheckWithInterval creates a health check with a custom interval.
func NewCallGraphHealthCheckWithInterval(checkChanged func() (int, error), interval time.Duration) *CallGraphHealthCheck {
	return &CallGraphHealthCheck{
		checkChanged: checkChanged,
		interval:     interval,
		done:         make(chan struct{}),
	}
}

// Run starts the periodic health check loop. It blocks until the context is
// cancelled or Close is called.
func (h *CallGraphHealthCheck) Run(ctx context.Context) {
	ticker := time.NewTicker(h.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return

		case <-h.done:
			return

		case <-ticker.C:
			h.tick()
		}
	}
}

// Close stops the health check loop.
func (h *CallGraphHealthCheck) Close() {
	select {
	case <-h.done:
		// Already closed.
	default:
		close(h.done)
	}
}

// tick runs one health check cycle.
func (h *CallGraphHealthCheck) tick() {
	if h.checkChanged == nil {
		return
	}

	n, err := h.checkChanged()
	if err != nil {
		slog.Warn("callgraph health check: sync failed", "err", err)
		return
	}

	if n > 0 {
		slog.Info("callgraph health check: synced changed files", "files", n)
	} else if n == 0 {
		// 0 = ran but nothing changed — normal.
		slog.Debug("callgraph health check: index is up to date")
	} else {
		// -1 = declined because a full build was already running.
		slog.Debug("callgraph health check: full build in progress, skipped")
	}
}
