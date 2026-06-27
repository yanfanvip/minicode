package tool

import "testing"

func TestCanonicalName(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"codebase_map", "codebase_map"},
		{"codebase_Map", "codebase_map"},
		{"codebase_ map", "codebase_map"},
		{" CodeBase_Map ", "codebase_map"},
		{"web_search", "web_search"},
	}
	for _, tt := range tests {
		if got := CanonicalName(tt.in); got != tt.want {
			t.Errorf("CanonicalName(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestForAgentFromRegistries_MergesFallback(t *testing.T) {
	primary := NewRegistry()
	primary.Register(ReadTool{})

	fallback := NewRegistry()
	fallback.Register(WebSearchTool{})

	tools := ForAgentFromRegistries([]string{"read", "web_search", "missing"}, primary, fallback)
	if len(tools) != 2 {
		t.Fatalf("expected 2 tools, got %d", len(tools))
	}
	if tools[0].ID() != "read" || tools[1].ID() != "web_search" {
		t.Fatalf("unexpected tools: %v, %v", tools[0].ID(), tools[1].ID())
	}
}

func TestResolveFromRegistries_CanonicalName(t *testing.T) {
	reg := NewRegistry()
	reg.Register(NewProjectIndexTool(nil))

	if got := ResolveFromRegistries("codebase_Map", reg, nil); got == nil {
		t.Fatal("expected codebase_map via canonical name")
	} else if got.ID() != "codebase_map" {
		t.Fatalf("got %q", got.ID())
	}
}
