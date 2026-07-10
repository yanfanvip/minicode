package server

import (
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/agent"
	"github.com/prasenjeet-symon/minicode/internal/bus"
	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	"github.com/prasenjeet-symon/minicode/internal/paths"
)

func TestEnsureCallGraphBuilt_skipsWhenDisabled(t *testing.T) {
	dir := t.TempDir()
	s := New(Options{Dir: dir})
	s.loopRunner = &agent.LoopRunner{CallGraphEnabled: false}
	s.pool = NewWorkspacePool(nil, nil)

	s.EnsureCallGraphBuilt(dir)

	s.cgBuildMu.Lock()
	running := s.cgBuildRunning
	s.cgBuildMu.Unlock()
	if running {
		t.Fatal("build should not start when callgraph disabled")
	}
}

func TestEnsureCallGraphBuilt_skipsWhenNodesExist(t *testing.T) {
	dir := t.TempDir()
	if err := paths.EnsureStateDirs(dir); err != nil {
		t.Fatal(err)
	}

	s := New(Options{Dir: dir})
	s.bus = bus.New(16)
	s.pool = NewWorkspacePool(nil, nil)
	s.loopRunner = &agent.LoopRunner{CallGraphEnabled: true}
	t.Cleanup(func() {
		if s.pool != nil {
			s.pool.CloseAll()
		}
	})

	ws, err := s.workspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ws.CallgraphStore.UpsertNode(callgraph.CallNode{
		Directory: dir,
		Package:   "main",
		Symbol:    "Main",
		FilePath:  "main.go",
		Line:      1,
		Kind:      callgraph.KindFunction,
	}); err != nil {
		t.Fatal(err)
	}

	s.EnsureCallGraphBuilt(dir)

	s.cgBuildMu.Lock()
	_, queued := s.cgAutoQueued[dir]
	running := s.cgBuildRunning
	s.cgBuildMu.Unlock()

	if running {
		t.Fatal("should not start build when nodes already exist")
	}
	if !queued {
		t.Fatal("expected dir marked when graph already populated")
	}
}
