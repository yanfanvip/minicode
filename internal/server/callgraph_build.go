package server

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
)

// StartCallGraphBuild kicks off a background full callgraph scan for dir.
func (s *Server) StartCallGraphBuild(dir string, rebuild bool) (bool, error) {
	dir = NormalizePath(dir)
	if dir == "" {
		return false, nil
	}

	ws, err := s.openWorkspace(dir)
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
		delete(s.cgEnsureScheduled, dir)
	}
	s.cgBuildRunning = true
	s.cgBuildDir = dir
	s.cgBuildMu.Unlock()

	go s.runCallGraphBuild(ws, dir, rebuild)
	return true, nil
}

func (s *Server) runCallGraphBuild(ws *WorkspaceHandle, dir string, rebuild bool) {
	slog.Info("callgraph build started", "dir", dir, "rebuild", rebuild, "semantic", ws.Semantic != nil)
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

	if ws.Semantic != nil {
		ws.Semantic.SetProgressHook(func(done, total, symbols, calls int, phase string) {
			if phase == "extract" && (done == 0 || done%50 == 0 || done == total) {
				slog.Debug("callgraph build progress", "dir", dir, "phase", phase, "filesDone", done, "filesTotal", total, "symbols", symbols)
			}
			if s.bus != nil {
				s.bus.Publish("callgraph.build.progress", map[string]string{
					"directory":  dir,
					"filesDone":  fmt.Sprintf("%d", done),
					"filesTotal": fmt.Sprintf("%d", total),
					"symbols":    fmt.Sprintf("%d", symbols),
					"calls":      fmt.Sprintf("%d", calls),
					"phase":      phase,
				})
			}
		})
		progress, err := ws.Semantic.Build(context.Background(), dir, rebuild)
		if err != nil {
			slog.Error("callgraph build failed", "dir", dir, "err", err)
			return
		}
		if progress != nil {
			slog.Info("callgraph build finished",
				"dir", dir,
				"files", progress.FilesDone,
				"symbols", progress.SymbolsWritten,
				"calls", progress.CallsWritten,
				"phase", progress.Phase,
			)
		}
		return
	}

	builder := callgraph.NewBuilder(ws.CallgraphStore, dir)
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

// scheduleCallGraphEnsureOnce kicks off a background build the first time a workspace
// is accessed via API after startup (not during server boot).
func (s *Server) scheduleCallGraphEnsureOnce(dir string) {
	if s == nil || !s.acceptingRequests || s.loopRunner == nil || !s.loopRunner.CallGraphEnabled {
		return
	}
	dir = NormalizePath(dir)
	if dir == "" {
		return
	}
	s.cgBuildMu.Lock()
	if s.cgEnsureScheduled == nil {
		s.cgEnsureScheduled = make(map[string]struct{})
	}
	if _, scheduled := s.cgEnsureScheduled[dir]; scheduled {
		s.cgBuildMu.Unlock()
		return
	}
	s.cgEnsureScheduled[dir] = struct{}{}
	s.cgBuildMu.Unlock()
	go s.EnsureCallGraphBuilt(dir)
}

// EnsureCallGraphBuilt starts a background build when the graph is empty and
// callgraph is enabled.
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

	ws, err := s.openWorkspace(dir)
	if err != nil {
		slog.Warn("callgraph auto-build: workspace unavailable", "dir", dir, "err", err)
		return
	}
	// Match the UI: skip when legacy callgraph nodes already exist.
	nodes, _, err := ws.CallgraphStore.Stats(dir)
	if err == nil && nodes > 0 {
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
