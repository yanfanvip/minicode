package server

import (
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/plan"
	"github.com/prasenjeet-symon/minicode/internal/task"
)

func TestAssignChainBranches_AllTasksShareBranch(t *testing.T) {
	p := &plan.Plan{ID: "pln_0123456789abcdef", Title: "Demo Plan"}
	tasks := []*task.Task{
		{ID: "t1", Title: "First"},
		{ID: "t2", Title: "Second", Dependencies: []string{"t1"}},
	}
	assignChainBranches(tasks, p)
	if tasks[0].ChainBranch == "" || tasks[1].ChainBranch == "" {
		t.Fatal("expected chain branch on all tasks")
	}
	if tasks[0].ChainBranch != tasks[1].ChainBranch {
		t.Fatalf("expected same chain branch, got %q and %q", tasks[0].ChainBranch, tasks[1].ChainBranch)
	}
}

func TestAllTasksCompleted(t *testing.T) {
	if allTasksCompleted(nil) {
		t.Fatal("empty tasks should not be complete")
	}
	done := []*task.Task{{Status: task.StatusCompleted}, {Status: task.StatusCompleted}}
	if !allTasksCompleted(done) {
		t.Fatal("expected completed")
	}
	pending := []*task.Task{{Status: task.StatusCompleted}, {Status: task.StatusPending}}
	if allTasksCompleted(pending) {
		t.Fatal("expected incomplete")
	}
}

func TestPlanChainBranch(t *testing.T) {
	branch := planChainBranch("pln_0123456789abcdef", "My Feature")
	if branch == "" {
		t.Fatal("expected branch name")
	}
	if branch[:6] != "chain/" {
		t.Fatalf("unexpected branch prefix: %q", branch)
	}
}
