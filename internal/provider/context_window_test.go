package provider

import (
	"testing"
)

func TestResolveContextWindowPriority(t *testing.T) {
	res := ResolveContextWindow(ResolveContextWindowInput{
		ModelID:      "gpt-4o",
		Override:     256_000,
		ProviderMeta: 128_000,
		CatalogExact: 128_000,
	})
	if res.Tokens != 256_000 || res.Source != ContextWindowSourceOverride {
		t.Fatalf("override should win: %+v", res)
	}

	res = ResolveContextWindow(ResolveContextWindowInput{
		ModelID:      "gpt-4o",
		ProviderMeta: 128_000,
		CatalogExact: 200_000,
	})
	if res.Tokens != 128_000 || res.Source != ContextWindowSourceProvider {
		t.Fatalf("explicit provider 128K must not be overwritten: %+v", res)
	}

	res = ResolveContextWindow(ResolveContextWindowInput{
		ModelID:      "gpt-4o",
		CatalogExact: CatalogExactContextWindow("gpt-4o"),
	})
	if res.Source != ContextWindowSourceCatalog || res.Tokens <= 0 {
		t.Fatalf("catalog exact expected: %+v", res)
	}
}

func TestExtractContextLengthFromModelEntry(t *testing.T) {
	got := extractContextLengthFromModelEntry(map[string]any{
		"id":             "openai/gpt-4o",
		"context_length": float64(128000),
		"top_provider":   map[string]any{"context_length": float64(200000)},
	})
	if got != 128000 {
		t.Fatalf("prefer top-level context_length, got %d", got)
	}
	got = extractContextLengthFromModelEntry(map[string]any{
		"id":           "x",
		"top_provider": map[string]any{"context_length": float64(256000)},
	})
	if got != 256000 {
		t.Fatalf("fallback top_provider, got %d", got)
	}
}

func TestParseNumCtxAndModelInfo(t *testing.T) {
	if got := parseNumCtx("num_ctx 8192\ntemperature 0.7"); got != 8192 {
		t.Fatalf("parameters num_ctx=%d", got)
	}
	if got := parseNumCtx("PARAMETER num_ctx 16384\nPARAMETER stop <|eot|>"); got != 16384 {
		t.Fatalf("modelfile num_ctx=%d", got)
	}
	info := map[string]any{
		"llama.context_length": float64(131072),
		"general.architecture": "llama",
	}
	if got := scanModelInfoContextLength(info); got != 131072 {
		t.Fatalf("arch context=%d", got)
	}
}
