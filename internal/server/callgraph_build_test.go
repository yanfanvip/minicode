package server

import (
	"testing"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/agent"
)

// TestWorkspace_DoesNotAutoBuildCallGraph 锁定「程序启动/打开 workspace 不自动
// 执行代码分析与图谱构建」：只有显式 /callgraph/build 路由
// （handleBuildCallGraph → StartCallGraphBuild）才允许启动后台构建。
func TestWorkspace_DoesNotAutoBuildCallGraph(t *testing.T) {
	dir := t.TempDir()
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
		t.Fatalf("workspace: %v", err)
	}

	// Give any wrongly-spawned background goroutine a chance to flip the flag.
	time.Sleep(50 * time.Millisecond)

	s.cgBuildMu.Lock()
	running := s.cgBuildRunning
	s.cgBuildMu.Unlock()
	if running {
		t.Fatal("opening a workspace must not auto-start a callgraph build")
	}
}
