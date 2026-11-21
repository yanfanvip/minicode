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

func TestResolveMaxOutputTokens(t *testing.T) {
	cases := []struct {
		mode string
		want int
	}{
		{"", MaxOutputTokensNone},
		{"none", MaxOutputTokensNone},
		{"low", MaxOutputTokensLow},
		{"medium", MaxOutputTokensMedium},
		{"high", MaxOutputTokensHigh},
	}
	for _, tc := range cases {
		if got := ResolveMaxOutputTokens(tc.mode); got != tc.want {
			t.Fatalf("mode %q = %d, want %d", tc.mode, got, tc.want)
		}
	}
}

func TestReasoningBudgetTokensFor(t *testing.T) {
	cases := []struct {
		mode string
		want int
	}{
		{"", 0},
		{"none", 0},
		{"low", ReasoningBudgetLow},
		{"medium", ReasoningBudgetMedium},
		{"high", ReasoningBudgetHigh},
	}
	for _, tc := range cases {
		if got := ReasoningBudgetTokensFor(tc.mode); got != tc.want {
			t.Fatalf("mode %q = %d, want %d", tc.mode, got, tc.want)
		}
	}
}

func TestApplyOpenAIOutputLimit_MiMoUsesMaxCompletionTokens(t *testing.T) {
	out := marshalOutputLimitBody(t, "mimo", MaxOutputTokensNone)
	if out["max_completion_tokens"] != float64(MaxOutputTokensNone) {
		t.Fatalf("max_completion_tokens = %#v", out["max_completion_tokens"])
	}
	if _, has := out["max_tokens"]; has {
		t.Fatalf("should not set max_tokens: %#v", out)
	}
}

func TestApplyOpenAIOutputLimit_BailianUsesMaxTokens(t *testing.T) {
	out := marshalOutputLimitBody(t, "bailian", MaxOutputTokensHigh)
	if out["max_tokens"] != float64(MaxOutputTokensHigh) {
		t.Fatalf("max_tokens = %#v", out["max_tokens"])
	}
	if _, has := out["max_completion_tokens"]; has {
		t.Fatalf("should not set max_completion_tokens: %#v", out)
	}
}
