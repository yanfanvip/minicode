package provider

import (
	"context"
	"encoding/json"
	"io"
	"strconv"
	"strings"
	"time"
)

func anyToInt(v any) int {
	switch t := v.(type) {
	case float64:
		return int(t)
	case float32:
		return int(t)
	case int:
		return t
	case int64:
		return int(t)
	case json.Number:
		n, _ := t.Int64()
		return int(n)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(t))
		return n
	default:
		return 0
	}
}

// extractContextLengthFromModelEntry pulls OpenRouter / OpenAI-compat context fields.
func extractContextLengthFromModelEntry(raw map[string]any) int {
	if raw == nil {
		return 0
	}
	if n := anyToInt(raw["context_length"]); n > 0 {
		return n
	}
	if n := anyToInt(raw["context_window"]); n > 0 {
		return n
	}
	if n := anyToInt(raw["max_model_len"]); n > 0 {
		return n
	}
	if top, ok := raw["top_provider"].(map[string]any); ok {
		if n := anyToInt(top["context_length"]); n > 0 {
			return n
		}
	}
	return 0
}

// enrichDynamicModelWindows fills context windows from provider metadata,
// catalog, or heuristics.
func (p *OpenAIProvider) enrichDynamicModelWindows(ctx context.Context, models []ModelInfo, rawEntries []map[string]any) {
	rawByID := make(map[string]map[string]any, len(rawEntries))
	for _, e := range rawEntries {
		if id, _ := e["id"].(string); id != "" {
			rawByID[id] = e
		}
	}
	for i := range models {
		m := &models[i]
		if raw, ok := rawByID[m.ID]; ok {
			if n := extractContextLengthFromModelEntry(raw); n > 0 {
				m.ContextWindowTokens = n
				m.ContextWindowSource = ContextWindowSourceProvider
				m.ContextWindowProbedAt = time.Now().UnixMilli()
				continue
			}
		}
		EnrichModelContextWindow(m)
	}
}

// decodeModelsResponseFlexible parses /v1/models while preserving raw maps for
// optional context_length fields that vary by vendor.
func decodeModelsResponseFlexible(r io.Reader) (entries []oaiModelEntry, raw []map[string]any, err error) {
	var envelope struct {
		Data []json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(r).Decode(&envelope); err != nil {
		return nil, nil, err
	}
	for _, item := range envelope.Data {
		var entry oaiModelEntry
		if err := json.Unmarshal(item, &entry); err != nil || entry.ID == "" {
			continue
		}
		entries = append(entries, entry)
		var m map[string]any
		if json.Unmarshal(item, &m) == nil {
			raw = append(raw, m)
		}
	}
	if entries == nil {
		entries = []oaiModelEntry{}
	}
	return entries, raw, nil
}

func annotateCatalogModel(m CatalogModel, providerID, defaultModel string) ModelInfo {
	tokens := m.ContextWindowTokens
	source := ContextWindowSourceCatalog
	if tokens <= 0 {
		res := ResolveContextWindow(ResolveContextWindowInput{
			ModelID:    m.ID,
			ProviderID: providerID,
		})
		tokens = res.Tokens
		source = res.Source
	}
	return ModelInfo{
		ID:                  m.ID,
		Name:                m.Name,
		ProviderID:          providerID,
		ActiveByDefault:     m.ActiveByDefault,
		Default:             m.ID == defaultModel,
		InputPricePerM:      m.InputPricePerM,
		OutputPricePerM:     m.OutputPricePerM,
		SupportsImages:      m.SupportsImages,
		ContextWindowTokens: tokens,
		ContextWindowSource: source,
	}
}
