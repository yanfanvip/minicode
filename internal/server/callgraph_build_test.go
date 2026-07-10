package server

import (
	"testing"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/agent"
	"github.com/prasenjeet-symon/minicode/internal/bus"
	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	"github.com/prasenjeet-symon/minicode/internal/paths"
)

func TestEnsureCallGraphBuilt_skipsWhenDisabled(t *testing.T) {
	dir := t.TempDir()
	s := New(Options{Dir: dir})
	s.acceptingRequests = true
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
	s.acceptingRequests = true
	s.bus = bus.New(16)
	s.pool = NewWorkspacePool(nil, nil)
	s.loopRunner = &agent.LoopRunner{CallGraphEnabled: true}
	t.Cleanup(func() {
		if s.pool != nil {
			s.pool.CloseAll()
		}
	})

	ws, err := s.openWorkspace(dir)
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

func TestScheduleCallGraphEnsureOnce_skipsDuringStartup(t *testing.T) {
	dir := t.TempDir()
	s := New(Options{Dir: dir})
	s.loopRunner = &agent.LoopRunner{CallGraphEnabled: true}
	s.pool = NewWorkspacePool(nil, nil)
	t.Cleanup(func() {
		if s.pool != nil {
			s.pool.CloseAll()
		}
	})

	s.scheduleCallGraphEnsureOnce(dir)

	time.Sleep(50 * time.Millisecond)

	s.cgBuildMu.Lock()
	scheduled := len(s.cgEnsureScheduled) > 0
	running := s.cgBuildRunning
	s.cgBuildMu.Unlock()
	if scheduled || running {
		t.Fatal("callgraph ensure should not run before acceptingRequests is true")
	}
}

func TestWorkspace_accessSchedulesEnsureOnce(t *testing.T) {
	dir := t.TempDir()
	if err := paths.EnsureStateDirs(dir); err != nil {
		t.Fatal(err)
	}

	s := New(Options{Dir: dir})
	s.acceptingRequests = true
	s.loopRunner = &agent.LoopRunner{CallGraphEnabled: true}
	s.pool = NewWorkspacePool(nil, nil)
	t.Cleanup(func() {
		if s.pool != nil {
			s.pool.CloseAll()
		}
	})

	if _, err := s.workspace(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := s.workspace(dir); err != nil {
		t.Fatal(err)
	}

	s.cgBuildMu.Lock()
	scheduled := len(s.cgEnsureScheduled)
	s.cgBuildMu.Unlock()
	if scheduled != 1 {
		t.Fatalf("expected ensure scheduled once, got %d", scheduled)
	}
}
