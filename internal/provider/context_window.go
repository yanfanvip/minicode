package provider

import "strings"

// Context window resolution sources, ordered by descending priority when
// ResolveContextWindow merges inputs.
const (
	ContextWindowSourceOverride  = "override"
	ContextWindowSourceProvider  = "provider"
	ContextWindowSourceCatalog   = "catalog"
	ContextWindowSourceHeuristic = "heuristic"
	ContextWindowSourceDefault   = "default"
)

const (
	DefaultContextWindowTokens = 128_000
	MinManagedContextWindow    = 64_000
)

// ContextWindowResolution is the effective window used by agent budgeting.
type ContextWindowResolution struct {
	Tokens int    `json:"tokens"`
	Source string `json:"source"`
}

// ResolveContextWindowInput carries optional window signals for a model.
// Priority: Override > ProviderMeta > CatalogExact > Heuristic > Default.
type ResolveContextWindowInput struct {
	ModelID      string
	ProviderID   string
	Override     int // user-configured override (>0)
	ProviderMeta int // live provider metadata (>0)
	CatalogExact int // exact catalog entry (>0)
}

// ResolveContextWindow returns the effective context window and its source.
func ResolveContextWindow(in ResolveContextWindowInput) ContextWindowResolution {
	if in.Override > 0 {
		return ContextWindowResolution{Tokens: in.Override, Source: ContextWindowSourceOverride}
	}
	if in.ProviderMeta > 0 {
		return ContextWindowResolution{Tokens: in.ProviderMeta, Source: ContextWindowSourceProvider}
	}
	if in.CatalogExact > 0 {
		return ContextWindowResolution{Tokens: in.CatalogExact, Source: ContextWindowSourceCatalog}
	}
	if tokens := HeuristicContextWindow(in.ModelID, in.ProviderID); tokens > 0 {
		return ContextWindowResolution{Tokens: tokens, Source: ContextWindowSourceHeuristic}
	}
	return ContextWindowResolution{Tokens: DefaultContextWindowTokens, Source: ContextWindowSourceDefault}
}

// CatalogExactContextWindow returns the explicit ContextWindowTokens for a
// known catalog model ID, or 0 when the model is not listed / has no explicit value.
func CatalogExactContextWindow(modelID string) int {
	id := strings.TrimSpace(modelID)
	if id == "" {
		return 0
	}
	for _, m := range AnthropicModels {
		if m.ID == id && m.ContextWindowTokens > 0 {
			return m.ContextWindowTokens
		}
	}
	for _, m := range OpenAIModels {
		if m.ID == id && m.ContextWindowTokens > 0 {
			return m.ContextWindowTokens
		}
	}
	// Strip OpenRouter-style vendor prefix for exact catalog match.
	if i := strings.LastIndex(id, "/"); i >= 0 && i+1 < len(id) {
		return CatalogExactContextWindow(id[i+1:])
	}
	return 0
}

// HeuristicContextWindow returns a conservative family-based estimate.
// Unlike DefaultContextWindowForModel, Ollama defaults conservatively to 32K
// unless the model ID embeds an explicit window hint.
func HeuristicContextWindow(modelID, providerID string) int {
	id := strings.ToLower(strings.TrimSpace(modelID))
	if id == "" {
		return 0
	}
	if providerID == "ollama" || strings.Contains(strings.ToLower(providerID), "ollama") {
		if n := parseEmbeddedContextHint(id); n > 0 {
			return n
		}
		return 32_000
	}
	return DefaultContextWindowForModel(modelID)
}

func parseEmbeddedContextHint(id string) int {
	switch {
	case strings.Contains(id, "1m") || strings.Contains(id, "1000k"):
		return 1_000_000
	case strings.Contains(id, "512k"):
		return 512_000
	case strings.Contains(id, "256k"):
		return 256_000
	case strings.Contains(id, "200k"):
		return 200_000
	case strings.Contains(id, "128k"):
		return 128_000
	case strings.Contains(id, "64k"):
		return 64_000
	case strings.Contains(id, "32k"):
		return 32_000
	case strings.Contains(id, "16k"):
		return 16_000
	case strings.Contains(id, "8k"):
		return 8_000
	default:
		return 0
	}
}

// EnrichModelContextWindow fills ContextWindowTokens / ContextWindowSource on m
// when tokens are missing, using catalog exact match then heuristics.
func EnrichModelContextWindow(m *ModelInfo) {
	if m == nil {
		return
	}
	if m.ContextWindowTokens > 0 {
		if m.ContextWindowSource == "" {
			m.ContextWindowSource = ContextWindowSourceProvider
		}
		return
	}
	res := ResolveContextWindow(ResolveContextWindowInput{
		ModelID:      m.ID,
		ProviderID:   m.ProviderID,
		CatalogExact: CatalogExactContextWindow(m.ID),
	})
	m.ContextWindowTokens = res.Tokens
	m.ContextWindowSource = res.Source
}

// defaultContextWindowTokens prefers an explicit value, else heuristic/default.
func defaultContextWindowTokens(modelID string, explicit int) int {
	res := ResolveContextWindow(ResolveContextWindowInput{
		ModelID:      modelID,
		CatalogExact: explicit,
		ProviderMeta: 0,
	})
	if explicit > 0 {
		return explicit
	}
	if exact := CatalogExactContextWindow(modelID); exact > 0 {
		return exact
	}
	return res.Tokens
}
