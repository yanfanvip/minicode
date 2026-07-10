package server

import (
	"context"
	"log/slog"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
)

// StartCallGraphBuild kicks off a background full callgraph scan for dir.
// When rebuild is true, existing nodes for the directory are deleted first.
// Returns started=false when a build is already running (any directory).
func (s *Server) StartCallGraphBuild(dir string, rebuild bool) (bool, error) {
	dir = NormalizePath(dir)
	if dir == "" {
		return false, nil
	}

	ws, err := s.workspace(dir)
	if err != nil {
		return false, err
	}

	s.cgBuildMu.Lock()
	if s.cgBuildRunning {
		s.cgBuildMu.Unlock()
		return false, nil
	}
	if rebuild {
		delete(s.cgAutoQueued, dir)
	}
	s.cgBuildRunning = true
	s.cgBuildDir = dir
	s.cgBuildMu.Unlock()

	if rebuild {
		if err := ws.CallgraphStore.DeleteNodesByDirectory(dir); err != nil {
			s.cgBuildMu.Lock()
			s.cgBuildRunning = false
			s.cgBuildDir = ""
			s.cgBuildMu.Unlock()
			return false, err
		}
	}

	go s.runCallGraphBuild(ws.CallgraphStore, dir)
	return true, nil
}

func (s *Server) runCallGraphBuild(store *callgraph.Store, dir string) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("callgraph build panicked", "dir", dir, "recover", r)
		}
		s.cgBuildMu.Lock()
		s.cgBuildRunning = false
		s.cgBuildDir = ""
		s.cgBuildMu.Unlock()
		if s.bus != nil {
			s.bus.Publish("callgraph.built", map[string]string{"directory": dir})
			s.bus.Publish("callgraph.updated", map[string]string{"directory": dir, "scope": "full"})
		}
	}()

	builder := callgraph.NewBuilder(store, dir)
	result, err := builder.Run(context.Background())
	if err != nil {
		slog.Error("callgraph build failed", "dir", dir, "err", err)
		return
	}
	slog.Info("callgraph build finished",
		"dir", dir,
		"files", result.FilesProcessed,
		"nodes", result.NodesUpserted,
		"edges", result.EdgesAdded,
		"errors", len(result.Errors),
	)
}

// EnsureCallGraphBuilt starts a background build when the graph is empty and
// callgraph is enabled. Safe to call repeatedly; at most one auto-build is
// queued per directory per server lifetime (manual rebuild clears the guard).
func (s *Server) EnsureCallGraphBuilt(dir string) {
	if s == nil || s.loopRunner == nil || !s.loopRunner.CallGraphEnabled {
		return
	}
	dir = NormalizePath(dir)
	if dir == "" {
		return
	}

	s.cgBuildMu.Lock()
	_, alreadyQueued := s.cgAutoQueued[dir]
	if alreadyQueued || s.cgBuildRunning {
		s.cgBuildMu.Unlock()
		return
	}
	s.cgBuildMu.Unlock()

	ws, err := s.workspace(dir)
	if err != nil {
		slog.Warn("callgraph auto-build: workspace unavailable", "dir", dir, "err", err)
		return
	}
	nodes, _, err := ws.CallgraphStore.Stats(dir)
	if err != nil {
		slog.Warn("callgraph auto-build: stats failed", "dir", dir, "err", err)
		return
	}
	if nodes > 0 {
		s.cgBuildMu.Lock()
		if s.cgAutoQueued == nil {
			s.cgAutoQueued = make(map[string]struct{})
		}
		s.cgAutoQueued[dir] = struct{}{}
		s.cgBuildMu.Unlock()
		return
	}

	started, err := s.StartCallGraphBuild(dir, false)
	if err != nil {
		slog.Warn("callgraph auto-build failed to start", "dir", dir, "err", err)
		s.cgBuildMu.Lock()
		if s.cgAutoQueued == nil {
			s.cgAutoQueued = make(map[string]struct{})
		}
		s.cgAutoQueued[dir] = struct{}{}
		s.cgBuildMu.Unlock()
		return
	}
	if !started {
		return
	}
	s.cgBuildMu.Lock()
	if s.cgAutoQueued == nil {
		s.cgAutoQueued = make(map[string]struct{})
	}
	s.cgAutoQueued[dir] = struct{}{}
	s.cgBuildMu.Unlock()
	slog.Info("callgraph auto-build started", "dir", dir)
}
