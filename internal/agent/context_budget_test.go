package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/provider"
)

func TestInferContextWindow(t *testing.T) {
	if got := inferContextWindow("claude-sonnet-4-6", "anthropic"); got != 200000 {
		t.Fatalf("claude window = %d, want 200000", got)
	}
	if got := inferContextWindow("qwen3", "ollama"); got != 32000 {
		t.Fatalf("ollama default window = %d, want 32000", got)
	}
}

func TestResolveContextProfileSoftLimit(t *testing.T) {
	p := ResolveContextProfile(nil, "claude-sonnet-4-6", nil)
	if p.ContextWindowTokens != 200000 {
		t.Fatalf("context window = %d", p.ContextWindowTokens)
	}
	if p.SoftLimitTokens >= p.HardLimitTokens {
		t.Fatalf("soft %d must be < hard %d", p.SoftLimitTokens, p.HardLimitTokens)
	}
}

func TestMergeCompactionSummary(t *testing.T) {
	first := mergeCompactionSummary("", "first chunk")
	if !containsAll(first, summarySectionHeader, "first chunk") {
		t.Fatalf("unexpected first summary: %q", first)
	}
	merged := mergeCompactionSummary(first, "second chunk")
	if !containsAll(merged, "first chunk", "second chunk", "---") {
		t.Fatalf("unexpected merged summary: %q", merged)
	}
}

func TestSplitMessagesByTokenBudget(t *testing.T) {
	msgs := []provider.ModelMessage{
		{Role: "user", Content: mustJSON("short")},
		{Role: "assistant", Content: mustJSON(strings.Repeat("x", 4000))},
		{Role: "user", Content: mustJSON("tail")},
	}
	old, recent := splitMessagesByTokenBudget(msgs, 500)
	if len(old) == 0 || len(recent) == 0 {
		t.Fatalf("expected split old=%d recent=%d", len(old), len(recent))
	}
}

func containsAll(s string, parts ...string) bool {
	for _, p := range parts {
		if !strings.Contains(s, p) {
			return false
		}
	}
	return true
}

func mustJSON(s string) json.RawMessage {
	b, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	return b
}
