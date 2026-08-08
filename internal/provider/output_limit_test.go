package provider

import (
	"encoding/json"
	"testing"
)

func marshalOutputLimitBody(t *testing.T, presetType string, tokens int) map[string]any {
	t.Helper()
	body := &oaiRequest{Model: "test", Messages: []oaiMessage{{Role: "user", Content: "hi"}}}
	applyOpenAIOutputLimit(body, presetType, WireTypeFor(presetType), tokens)
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestResolveMaxOutputTokensForAgent(t *testing.T) {
	if got := ResolveMaxOutputTokensForAgent("plan", ""); got != 4096 {
		t.Fatalf("plan off = %d, want 4096", got)
	}
	if got := ResolveMaxOutputTokensForAgent("build", "high"); got != ReasoningMaxOutputTokens {
		t.Fatalf("build high = %d, want %d", got, ReasoningMaxOutputTokens)
	}
	if got := ResolveMaxOutputTokensForAgent("plan", "high"); got != 12288 {
		t.Fatalf("plan high = %d, want 12288", got)
	}
}

func TestResolveMaxOutputTokens(t *testing.T) {
	if got := ResolveMaxOutputTokens(""); got != DefaultMaxOutputTokens {
		t.Fatalf("empty = %d, want %d", got, DefaultMaxOutputTokens)
	}
	if got := ResolveMaxOutputTokens("none"); got != DefaultMaxOutputTokens {
		t.Fatalf("off = %d, want %d", got, DefaultMaxOutputTokens)
	}
	if got := ResolveMaxOutputTokens("high"); got != ReasoningMaxOutputTokens {
		t.Fatalf("high = %d, want %d", got, ReasoningMaxOutputTokens)
	}
}

func TestApplyOpenAIOutputLimit_MiMoUsesMaxCompletionTokens(t *testing.T) {
	out := marshalOutputLimitBody(t, "mimo", DefaultMaxOutputTokens)
	if out["max_completion_tokens"] != float64(DefaultMaxOutputTokens) {
		t.Fatalf("max_completion_tokens = %#v", out["max_completion_tokens"])
	}
	if _, has := out["max_tokens"]; has {
		t.Fatalf("should not set max_tokens: %#v", out)
	}
}

func TestApplyOpenAIOutputLimit_BailianUsesMaxTokens(t *testing.T) {
	out := marshalOutputLimitBody(t, "bailian", ReasoningMaxOutputTokens)
	if out["max_tokens"] != float64(ReasoningMaxOutputTokens) {
		t.Fatalf("max_tokens = %#v", out["max_tokens"])
	}
	if _, has := out["max_completion_tokens"]; has {
		t.Fatalf("should not set max_completion_tokens: %#v", out)
	}
}
