package server

import (
	"testing"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/agent"
)

// TestWorkspace_DoesNotAutoBuildDocIndex locks in the removal of the doc RAG
// index auto-build on workspace open: opening a workspace must not spawn a
// background indexer.Run() — only the explicit /docindex/build route
// (handleBuildDocIndex) may start one now.
func TestWorkspace_DoesNotAutoBuildDocIndex(t *testing.T) {
	dir := t.TempDir()
	s := New(Options{Dir: dir})
	s.acceptingRequests = true
	s.loopRunner = &agent.LoopRunner{CallGraphEnabled: false}
	s.pool = NewWorkspacePool(nil, nil)
	t.Cleanup(func() {
		if s.pool != nil {
			s.pool.CloseAll()
		}
	})

	if _, err := s.workspace(dir); err != nil {
		t.Fatalf("workspace: %v", err)
	}

	// Give any wrongly-spawned background goroutine a chance to flip the flag.
	time.Sleep(50 * time.Millisecond)

	s.docindexMu.Lock()
	running := s.docindexRunning
	s.docindexMu.Unlock()
	if running {
		t.Fatal("opening a workspace must not auto-start a doc index build")
	}
}
