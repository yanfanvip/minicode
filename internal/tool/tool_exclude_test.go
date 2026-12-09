package tool

import (
	"context"
	"encoding/json"
	"testing"
)

func TestExcludeFromTools(t *testing.T) {
	def := func(id string) ToolDef { return stubTool{id: id} }
	in := []ToolDef{def("read"), def("callgraph"), def("grep")}

	out := ExcludeFromTools(in, "CallGraph")
	if len(out) != 2 || out[0].ID() != "read" || out[1].ID() != "grep" {
		t.Fatalf("unexpected result: %v", idsOf(out))
	}
	// 原切片不被改动，空 ids 原样返回。
	if len(in) != 3 {
		t.Fatalf("input mutated: %v", idsOf(in))
	}
	if got := ExcludeFromTools(in); len(got) != 3 {
		t.Fatalf("empty ids should keep all: %v", idsOf(got))
	}
}

type stubTool struct{ id string }

func (s stubTool) ID() string          { return s.id }
func (s stubTool) Description() string { return s.id }
func (s stubTool) Parameters() json.RawMessage {
	return json.RawMessage(`{}`)
}
func (s stubTool) Execute(ctx context.Context, args json.RawMessage, tctx Context) (Result, error) {
	return Result{}, nil
}

func idsOf(tools []ToolDef) []string {
	out := make([]string, 0, len(tools))
	for _, t := range tools {
		out = append(out, t.ID())
	}
	return out
}
