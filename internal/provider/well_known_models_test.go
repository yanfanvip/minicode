package provider

import "testing"

func TestLookupWellKnownContextWindow_PopularModels(t *testing.T) {
	cases := []struct {
		id   string
		want int
	}{
		{"gpt-4o", 128000},
		{"openai/gpt-4o", 128000},
		{"gpt-4.1", 1000000},
		{"claude-sonnet-4-6", 200000},
		{"anthropic/claude-sonnet-4.6", 200000}, // dot vs dash normalization
		{"gemini-2.5-pro", 1000000},
		{"google/gemini-2.5-pro", 1000000},
		{"deepseek-chat", 128000},
		{"deepseek-v4-flash", 1000000},
		{"qwen3-max", 256000},
		{"qwen3.5-plus", 1000000},
		{"kimi-k2.6", 256000},
		{"moonshot-v1-128k", 128000},
		{"glm-5.1", 198000},
		{"glm-5.2", 1000000},
		{"MiniMax-M2.5", 192000},
		{"mimo-v2", 1000000},
		{"doubao-pro-256k", 256000},
		{"grok-4", 256000},
		{"llama-4-scout", 10000000},
		{"meta-llama/llama-4-maverick", 1000000},
		{"mistral-large-3", 256000},
		{"ernie-5.1", 256000},
	}
	for _, tt := range cases {
		got := CatalogExactContextWindow(tt.id)
		if got != tt.want {
			t.Fatalf("%s: got %d want %d", tt.id, got, tt.want)
		}
	}
}

func TestDefaultContextWindowForModel_FamilyHeuristics(t *testing.T) {
	if got := DefaultContextWindowForModel("custom-qwen3-coder-plus-local"); got != 256000 {
		t.Fatalf("qwen3-coder family = %d", got)
	}
	if got := DefaultContextWindowForModel("vendor/deepseek-v4-pro-exp"); got != 1000000 {
		t.Fatalf("deepseek-v4 family = %d", got)
	}
	if got := DefaultContextWindowForModel("my-mimo-agent"); got != 1000000 {
		t.Fatalf("mimo family = %d", got)
	}
}

func TestEnrichModelContextWindow_FromCatalog(t *testing.T) {
	m := ModelInfo{ID: "deepseek-chat", ProviderID: "deepseek"}
	EnrichModelContextWindow(&m)
	if m.ContextWindowTokens != 128000 {
		t.Fatalf("tokens=%d", m.ContextWindowTokens)
	}
	if m.ContextWindowSource != ContextWindowSourceCatalog {
		t.Fatalf("source=%s", m.ContextWindowSource)
	}
}
