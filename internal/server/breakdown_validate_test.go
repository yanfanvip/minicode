package server

import (
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/agent"
)

func TestBuildTaskPrompt_NoLiteralBackslashN(t *testing.T) {
	prompt := buildTaskPrompt("添加认证", "task/add-auth", "修改 internal/auth/handler.go")
	if strings.Contains(prompt, `---\n`) {
		t.Fatalf("prompt contains literal \\n in separator: %q", prompt)
	}
	if !strings.Contains(prompt, "---\n\n修改 internal/auth/handler.go\n\n---\n\n") {
		t.Fatalf("unexpected prompt format:\n%s", prompt)
	}
}

func TestValidateTaskDefs_RejectsMultipleDependencies(t *testing.T) {
	defs := []agent.TaskDefinition{
		{Title: "A", Description: "改 `internal/a.go`", Dependencies: []int{}},
		{Title: "B", Description: "改 `internal/b.go`", Dependencies: []int{}},
		{Title: "C", Description: "改 `internal/c.go`", Dependencies: []int{}},
		{Title: "D", Description: "改 `internal/d.go`", Dependencies: []int{}},
		{Title: "E", Description: "改 `internal/e.go`", Dependencies: []int{}},
		{Title: "F", Description: "改 `internal/f.go`", Dependencies: []int{}},
		{Title: "G", Description: "改 `internal/g.go`", Dependencies: []int{}},
		{Title: "X", Description: "改 `internal/x.go`", Dependencies: []int{0, 1, 2, 3, 4, 5, 6}},
	}
	if err := validateTaskDefs(defs); err == nil {
		t.Fatal("expected error for multiple dependencies (>5)")
	}
}

func TestValidateTaskDefs_AllowsUpToFiveDependencies(t *testing.T) {
	defs := []agent.TaskDefinition{
		{Title: "A", Description: "改 `internal/a.go`", Dependencies: []int{}},
		{Title: "B", Description: "改 `internal/b.go`", Dependencies: []int{}},
		{Title: "C", Description: "改 `internal/c.go`", Dependencies: []int{}},
		{Title: "D", Description: "改 `internal/d.go`", Dependencies: []int{}},
		{Title: "E", Description: "改 `internal/e.go`", Dependencies: []int{}},
		{Title: "F", Description: "改 `internal/f.go`", Dependencies: []int{}},
		{Title: "X", Description: "改 `internal/x.go`", Dependencies: []int{0, 1, 2, 3, 4}},
	}
	if err := validateTaskDefs(defs); err != nil {
		t.Fatalf("expected up to 5 dependencies to be allowed: %v", err)
	}
}

func TestValidateTaskDefs_AutoWiresParallelFileOverlap(t *testing.T) {
	defs := []agent.TaskDefinition{
		{Title: "A", Description: "编辑 `internal/foo.go` 添加类型", Dependencies: []int{}},
		{Title: "B", Description: "更新 internal/foo.go 中的函数", Dependencies: []int{}},
	}
	if err := validateTaskDefs(defs); err != nil {
		t.Fatalf("expected auto-wire to succeed, got: %v", err)
	}
	// B should now depend on A (auto-wired).
	if len(defs[1].Dependencies) != 1 || defs[1].Dependencies[0] != 0 {
		t.Fatalf("expected B to depend on A after auto-wire, got deps: %v", defs[1].Dependencies)
	}
}

func TestValidateTaskDefs_AutoWireCreatesCycle(t *testing.T) {
	// Three tasks in a chain A→B→C, all sharing a file.
	// Auto-wire would add C→A, creating a cycle A→B→C→A.
	defs := []agent.TaskDefinition{
		{Title: "A", Description: "编辑 `internal/foo.go`", Dependencies: []int{1}},
		{Title: "B", Description: "修改 internal/foo.go", Dependencies: []int{2}},
		{Title: "C", Description: "改 `internal/foo.go`", Dependencies: []int{}},
	}
	if err := validateTaskDefs(defs); err == nil {
		t.Fatal("expected cycle error after auto-wire")
	}
}

func TestValidateTaskDefs_AllowsSequentialSharedFiles(t *testing.T) {
	defs := []agent.TaskDefinition{
		{Title: "A", Description: "编辑 `internal/foo.go`", Dependencies: []int{}},
		{Title: "B", Description: "继续修改 internal/foo.go", Dependencies: []int{0}},
	}
	if err := validateTaskDefs(defs); err != nil {
		t.Fatalf("expected sequential shared file to pass: %v", err)
	}
}
