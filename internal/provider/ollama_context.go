package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ollamaShowResponse is a subset of POST /api/show.
type ollamaShowResponse struct {
	Modelfile  string         `json:"modelfile"`
	Parameters string         `json:"parameters"`
	ModelInfo  map[string]any `json:"model_info"`
	Details    map[string]any `json:"details"`
}

var numCtxRe = regexp.MustCompile(`(?i)(?:^|\s)PARAMETER\s+num_ctx\s+(\d+)`)
var numCtxParamRe = regexp.MustCompile(`(?i)(?:^|\n)\s*num_ctx\s+(\d+)`)

// probeOllamaContextWindow queries /api/show and returns min(num_ctx, architecture context_length).
func (p *OpenAIProvider) probeOllamaContextWindow(ctx context.Context, modelID string) (tokens int, ok bool) {
	base := strings.TrimRight(p.baseURL, "/")
	// OpenAI-compat base is typically .../v1; native show is at host root /api/show.
	nativeBase := strings.TrimSuffix(base, "/v1")
	url := nativeBase + "/api/show"

	body, _ := json.Marshal(map[string]string{"model": modelID})
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(body))
	if err != nil {
		return 0, false
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if p.apiKey != "" {
		token := p.apiKey
		if !strings.Contains(token, " ") {
			token = "Bearer " + token
		}
		req.Header.Set("Authorization", token)
	}

	client := &http.Client{Timeout: 8 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		slog.Debug("ollama show failed", "model", modelID, "err", err)
		return 0, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		slog.Debug("ollama show non-200", "model", modelID, "status", resp.StatusCode, "body", string(b))
		return 0, false
	}

	var show ollamaShowResponse
	if err := json.NewDecoder(resp.Body).Decode(&show); err != nil {
		return 0, false
	}
	arch := scanModelInfoContextLength(show.ModelInfo)
	cfg := parseNumCtx(show.Parameters)
	if cfg == 0 {
		cfg = parseNumCtx(show.Modelfile)
	}
	switch {
	case cfg > 0 && arch > 0:
		if cfg < arch {
			return cfg, true
		}
		return arch, true
	case cfg > 0:
		return cfg, true
	case arch > 0:
		return arch, true
	default:
		return 0, false
	}
}

func scanModelInfoContextLength(info map[string]any) int {
	if info == nil {
		return 0
	}
	best := 0
	for k, v := range info {
		lk := strings.ToLower(k)
		if !strings.Contains(lk, "context_length") && !strings.Contains(lk, "context_window") {
			continue
		}
		n := anyToInt(v)
		if n > best {
			best = n
		}
	}
	return best
}

func parseNumCtx(text string) int {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0
	}
	if m := numCtxRe.FindStringSubmatch(text); len(m) == 2 {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	if m := numCtxParamRe.FindStringSubmatch(text); len(m) == 2 {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	return 0
}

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
// Ollama /api/show, catalog, or heuristics.
func (p *OpenAIProvider) enrichDynamicModelWindows(ctx context.Context, models []ModelInfo, rawEntries []map[string]any) {
	rawByID := make(map[string]map[string]any, len(rawEntries))
	for _, e := range rawEntries {
		if id, _ := e["id"].(string); id != "" {
			rawByID[id] = e
		}
	}
	isOllama := p.id == "ollama" || p.presetType == WireOllama || p.presetType == "ollama"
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
		if isOllama {
			if n, ok := p.probeOllamaContextWindow(ctx, m.ID); ok && n > 0 {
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

// ensureFallbackContextWindows annotates static Ollama fallback lists.
func ensureFallbackContextWindows(models []ModelInfo) []ModelInfo {
	out := make([]ModelInfo, len(models))
	copy(out, models)
	for i := range out {
		if out[i].ContextWindowTokens == 0 {
			EnrichModelContextWindow(&out[i])
		} else if out[i].ContextWindowSource == "" {
			out[i].ContextWindowSource = ContextWindowSourceHeuristic
		}
	}
	return out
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