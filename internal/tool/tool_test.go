package tool

import "testing"

// TestForAgentFromRegistries_DedupsCaseInsensitively guards against a
// regression where the dedup map was keyed by the raw, pre-canonicalization
// tool id string: two differently-cased entries resolving to the identical
// underlying ToolDef were not recognized as duplicates, so the same tool
// could be sent to the LLM provider twice in one request.
func TestForAgentFromRegistries_DedupsCaseInsensitively(t *testing.T) {
	reg := NewRegistry()
	reg.Register(ReadTool{})
	reg.Register(BashTool{})

	result := ForAgentFromRegistries([]string{"read", "Read", "bash", "read "}, reg, nil)

	if len(result) != 2 {
		t.Fatalf("expected 2 distinct tools, got %d: %v", len(result), toolIDsOf(result))
	}
	seen := make(map[string]bool, len(result))
	for _, td := range result {
		if seen[td.ID()] {
			t.Fatalf("tool %q appears more than once in result", td.ID())
		}
		seen[td.ID()] = true
	}
}

func toolIDsOf(defs []ToolDef) []string {
	ids := make([]string, len(defs))
	for i, d := range defs {
		ids[i] = d.ID()
	}
	return ids
}
