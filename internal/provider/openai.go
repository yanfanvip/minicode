package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/id"
)

// OpenAIProvider implements Provider for the OpenAI Chat Completions API.
// Also used for OpenRouter and Ollama (same API format, different base URL).
type OpenAIProvider struct {
	id         string
	apiKey     string
	model      string
	baseURL    string
	presetType string // stored provider_type from DB (preset id or wire type)

	// cachedModels caches models fetched from /v1/models for Ollama cloud.
	// Nil means not yet fetched; empty slice means fetched but none found.
	cachedModels []ModelInfo
	modelsOnce   sync.Once
	modelsMu     sync.Mutex
}

func (p *OpenAIProvider) Embed(ctx context.Context, inputs []string) ([][]float32, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	model := p.model
	// Prefer an embedding model if the current model is a chat model.
	// For OpenAI, users typically use text-embedding-3-small/large.
	// Allow override via MINICODE_EMBED_MODEL env var.
	if embedModel := os.Getenv("MINICODE_EMBED_MODEL"); embedModel != "" {
		model = embedModel
	} else if !isEmbeddingModel(model) {
		model = "text-embedding-3-small"
	}

	// OpenAI embeddings endpoint
	url := strings.TrimRight(p.baseURL, "/") + "/embeddings"

	type embedRequest struct {
		Model string   `json:"model"`
		Input []string `json:"input"`
	}
	type embedResponse struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
		Usage struct {
			PromptTokens int `json:"prompt_tokens"`
			TotalTokens  int `json:"total_tokens"`
		} `json:"usage"`
	}

	body, err := json.Marshal(embedRequest{Model: model, Input: inputs})
	if err != nil {
		return nil, fmt.Errorf("marshal embed request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create embed request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if p.apiKey != "" {
		token := p.apiKey
		if !strings.Contains(token, " ") {
			token = "Bearer " + token
		}
		httpReq.Header.Set("Authorization", token)
	}

	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("send embed request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("%s embed API error %d: %s", p.id, resp.StatusCode, string(body))
	}

	var out embedResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("decode embed response: %w", err)
	}

	vecs := make([][]float32, len(inputs))
	for _, d := range out.Data {
		vecs[d.Index] = d.Embedding
	}
	return vecs, nil
}

func (p *OpenAIProvider) EmbedModel() string {
	if embedModel := os.Getenv("MINICODE_EMBED_MODEL"); embedModel != "" {
		return embedModel
	}
	if isEmbeddingModel(p.model) {
		return p.model
	}
	return "text-embedding-3-small"
}

func isEmbeddingModel(model string) bool {
	m := strings.ToLower(model)
	return strings.Contains(m, "embed")
}

// NewEmbedProvider creates an OpenAIProvider configured for embedding.
// providerID must be "openai", "openrouter", or "ollama".
// If apiKey is non-empty it overrides the env var key.
// If model is non-empty it is stored as the provider model (used for embedding).
// Deprecated: Use NewEmbedProviderWithConfig for full control over baseURL.
func NewEmbedProvider(providerID, apiKey, model string) (*OpenAIProvider, error) {
	return NewEmbedProviderWithConfig(providerID, apiKey, model, "")
}

// NewEmbedProviderWithConfig creates an OpenAIProvider configured for embedding with
// optional apiKey, model, and baseURL overrides. Env-var values are used as the
// base; non-empty parameters override them.
func NewEmbedProviderWithConfig(providerID, apiKey, model, baseURL string) (*OpenAIProvider, error) {
	var p *OpenAIProvider
	switch providerID {
	case "openai":
		p = NewOpenAIProvider()
	case "openrouter":
		p = NewOpenRouterProvider()
	case "ollama":
		p = NewOllamaProvider()
	case "openai_compat":
		p = NewCompatibleProvider("openai_compat", apiKey, baseURL, WireOpenAICompat)
	default:
		if IsCustomProviderID(providerID) {
			p = NewCompatibleProvider(providerID, apiKey, baseURL, WireOpenAICompat)
		} else {
			return nil, fmt.Errorf("unknown embed provider %q; must be openai, openrouter, ollama, openai_compat, custom/<name>, or local", providerID)
		}
	}
	if apiKey != "" {
		p.apiKey = apiKey
	}
	if model != "" {
		p.model = model
	}
	if baseURL != "" {
		p.baseURL = baseURL
	}
	return p, nil
}

// NewCompatibleProvider creates an OpenAI-compatible provider for a custom base URL.
// id must be "openai_compat" or "custom/<slug>".
func NewCompatibleProvider(id, apiKey, baseURL, presetType string) *OpenAIProvider {
	if baseURL == "" {
		baseURL = "http://localhost:11434/v1"
	}
	if presetType == "" {
		presetType = WireOpenAICompat
	}
	return &OpenAIProvider{
		id:         id,
		apiKey:     apiKey,
		model:      "",
		baseURL:    baseURL,
		presetType: presetType,
	}
}

func NewOpenAIProvider() *OpenAIProvider {
	apiKey := os.Getenv("OPENAI_API_KEY")
	model := os.Getenv("OPENAI_MODEL")
	if model == "" {
		model = "gpt-4o"
	}
	baseURL := os.Getenv("OPENAI_BASE_URL")
	if baseURL == "" {
		baseURL = "https://api.openai.com/v1"
	}
	return &OpenAIProvider{id: "openai", apiKey: apiKey, model: model, baseURL: baseURL}
}

// NewOpenRouterProvider creates an OpenAI-compatible provider for OpenRouter.
func NewOpenRouterProvider() *OpenAIProvider {
	apiKey := os.Getenv("OPENROUTER_API_KEY")
	model := os.Getenv("OPENROUTER_MODEL")
	if model == "" {
		model = "openai/gpt-4o"
	}
	return &OpenAIProvider{
		id:      "openrouter",
		apiKey:  apiKey,
		model:   model,
		baseURL: "https://openrouter.ai/api/v1",
	}
}

// NewOllamaProvider creates an OpenAI-compatible provider for Ollama.
// When OLLAMA_BASE_URL points to a cloud endpoint (not localhost), the model
// list is fetched dynamically from /v1/models. For local Ollama, a static
// fallback list is used.
func NewOllamaProvider() *OpenAIProvider {
	baseURL := os.Getenv("OLLAMA_BASE_URL")
	// ✅ 修复: 不要设置默认值,让调用方通过 NewProviderWithConfig 传入数据库配置
	apiKey := os.Getenv("OLLAMA_API_KEY")
	model := os.Getenv("OLLAMA_MODEL")
	if model == "" {
		if baseURL != "" && isCloudURL(baseURL) {
			model = "qwen3-coder-next"
		} else {
			model = "qwen3"
		}
	}
	return &OpenAIProvider{
		id:      "ollama",
		apiKey:  apiKey,
		model:   model,
		baseURL: baseURL, // ✅ 可能为空,由调用方覆盖
	}
}

func (p *OpenAIProvider) ID() string { return p.id }

// RefreshModels clears the cached model list so the next call to Models()
// will re-fetch from the endpoint (for cloud providers).
// Not safe to call concurrently with Models().
func (p *OpenAIProvider) RefreshModels() {
	p.modelsMu.Lock()
	p.cachedModels = nil
	p.modelsOnce = sync.Once{}
	p.modelsMu.Unlock()
}

// isCloudOllama returns true if the base URL points to a remote/cloud endpoint
// (i.e. not localhost or a local network address).
func isCloudURL(baseURL string) bool {
	u := strings.ToLower(baseURL)
	if strings.Contains(u, "localhost") || strings.Contains(u, "127.0.0.1") || strings.Contains(u, "0.0.0.0") {
		return false
	}
	if strings.Contains(u, "://10.") || strings.Contains(u, "://192.168.") || strings.Contains(u, "://172.16.") || strings.Contains(u, "://172.17.") || strings.Contains(u, "://172.18.") || strings.Contains(u, "://172.19.") || strings.Contains(u, "://172.20.") || strings.Contains(u, "://172.21.") || strings.Contains(u, "://172.22.") || strings.Contains(u, "://172.23.") || strings.Contains(u, "://172.24.") || strings.Contains(u, "://172.25.") || strings.Contains(u, "://172.26.") || strings.Contains(u, "://172.27.") || strings.Contains(u, "://172.28.") || strings.Contains(u, "://172.29.") || strings.Contains(u, "://172.30.") || strings.Contains(u, "://172.31.") {
		return false
	}
	return true
}

// oaiModelsResponse is the response from GET /v1/models (OpenAI-compatible).
type oaiModelsResponse struct {
	Data []oaiModelEntry `json:"data"`
}

type oaiModelEntry struct {
	ID      string `json:"id"`
	Name    string `json:"name"` // populated by OpenRouter, empty for Ollama
	Object  string `json:"object"`
	OwnedBy string `json:"owned_by"`
}

// fetchDynamicModels fetches the model list from /v1/models for cloud providers.
// Returns nil if fetching fails (use static fallback). Returns an empty non-nil
// slice if the endpoint returns an empty list (cached to avoid re-fetching).
func (p *OpenAIProvider) fetchDynamicModels(ctx context.Context) []ModelInfo {
	if strings.TrimSpace(p.baseURL) == "" {
		return nil
	}
	url := strings.TrimRight(p.baseURL, "/") + "/models"

	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		slog.Warn("failed to create models request", "provider", p.id, "err", err)
		return nil
	}
	req.Header.Set("Accept", "application/json")
	if p.apiKey != "" {
		token := p.apiKey
		if !strings.Contains(token, " ") {
			token = "Bearer " + token
		}
		req.Header.Set("Authorization", token)
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		slog.Warn("failed to fetch models from endpoint", "provider", p.id, "url", url, "err", err)
		return nil
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		slog.Warn("models endpoint returned non-200", "provider", p.id, "status", resp.StatusCode, "body", string(body))
		return nil
	}

	entries, rawEntries, err := decodeModelsResponseFlexible(resp.Body)
	if err != nil {
		slog.Warn("failed to decode models response", "provider", p.id, "err", err)
		return nil
	}

	var models []ModelInfo
	for _, m := range entries {
		name := m.Name
		if name == "" {
			name = m.ID
		}
		models = append(models, ModelInfo{
			ID:             m.ID,
			Name:           name,
			ProviderID:     p.id,
			SupportsImages: modelNameSuggestsVision(m.ID),
		})
	}
	p.enrichDynamicModelWindows(ctx, models, rawEntries)
	slog.Debug("dynamically fetched models from endpoint", "provider", p.id, "count", len(models))
	if models == nil {
		models = []ModelInfo{}
	}
	return models
}

// openRouterActiveDefaults is the curated subset that starts enabled.
// All other live-fetched OpenRouter models are fetched but disabled until the user enables them.
var openRouterActiveDefaults = map[string]bool{
		"openai/gpt-4o":                     true,
	"openai/o4-mini":                    true,
	"google/gemini-2.5-pro":             true,
	"deepseek/deepseek-r1":              true,
	"meta-llama/llama-3.3-70b-instruct": true,
}

// ollamaLocalFallback is used when local Ollama is not running or has no models pulled.
// visionModelHints are substrings of model IDs from known multimodal families.
// Used to infer image support for dynamically-fetched models (OpenRouter/Ollama)
// that carry no capability metadata. Conservative by design — unknown models
// stay text-only.
var visionModelHints = []string{
	"gpt-4o", "gpt-4.1", "gpt-5", "o1", "o3", "o4",
	"claude", "gemini", "grok-vision", "pixtral",
	"llava", "bakllava", "moondream", "minicpm-v",
	"-vision", "vision-", "qwen2-vl", "qwen2.5-vl", "llama-3.2-11b", "llama-3.2-90b",
}

// modelNameSuggestsVision reports whether a model ID looks like a multimodal model.
func modelNameSuggestsVision(modelID string) bool {
	id := strings.ToLower(modelID)
	for _, hint := range visionModelHints {
		if strings.Contains(id, hint) {
			return true
		}
	}
	return false
}

var ollamaLocalFallback = []ModelInfo{
	{ID: "qwen3", Name: "Qwen3", ProviderID: "ollama", ActiveByDefault: true, ContextWindowTokens: 32000, ContextWindowSource: ContextWindowSourceHeuristic},
	{ID: "llama3.1", Name: "Llama 3.1", ProviderID: "ollama", ActiveByDefault: true, ContextWindowTokens: 128000, ContextWindowSource: ContextWindowSourceHeuristic},
	{ID: "deepseek-coder-v2", Name: "DeepSeek Coder V2", ProviderID: "ollama", ActiveByDefault: true, ContextWindowTokens: 128000, ContextWindowSource: ContextWindowSourceHeuristic},
	{ID: "mistral", Name: "Mistral", ProviderID: "ollama", ActiveByDefault: false, ContextWindowTokens: 32000, ContextWindowSource: ContextWindowSourceHeuristic},
	{ID: "codellama", Name: "Code Llama", ProviderID: "ollama", ActiveByDefault: false, ContextWindowTokens: 16000, ContextWindowSource: ContextWindowSourceHeuristic},
	{ID: "qwen3.5", Name: "Qwen3.5", ProviderID: "ollama", ActiveByDefault: false, ContextWindowTokens: 128000, ContextWindowSource: ContextWindowSourceHeuristic},
	{ID: "qwen3-coder-next", Name: "Qwen3 Coder Next", ProviderID: "ollama", ActiveByDefault: false, ContextWindowTokens: 256000, ContextWindowSource: ContextWindowSourceHeuristic},
	{ID: "deepseek-v4-flash", Name: "DeepSeek V4 Flash", ProviderID: "ollama", ActiveByDefault: false, ContextWindowTokens: 1000000, ContextWindowSource: ContextWindowSourceHeuristic},
}

// ollamaCloudFallback is used when the cloud Ollama endpoint is unreachable.
var ollamaCloudFallback = []ModelInfo{
	{ID: "qwen3-coder-next", Name: "Qwen3 Coder Next", ProviderID: "ollama", ActiveByDefault: true, ContextWindowTokens: 256000, ContextWindowSource: ContextWindowSourceHeuristic},
	{ID: "kimi-k2.6", Name: "Kimi K2.6", ProviderID: "ollama", ActiveByDefault: true, ContextWindowTokens: 256000, ContextWindowSource: ContextWindowSourceHeuristic},
	{ID: "deepseek-v4-flash", Name: "DeepSeek V4 Flash", ProviderID: "ollama", ActiveByDefault: true, ContextWindowTokens: 1000000, ContextWindowSource: ContextWindowSourceHeuristic},
	{ID: "glm-5.1", Name: "GLM-5.1", ProviderID: "ollama", ActiveByDefault: false, ContextWindowTokens: 198000, ContextWindowSource: ContextWindowSourceHeuristic},
	{ID: "deepseek-v4-pro", Name: "DeepSeek V4 Pro", ProviderID: "ollama", ActiveByDefault: false, ContextWindowTokens: 1000000, ContextWindowSource: ContextWindowSourceHeuristic},
	{ID: "mistral-large-3", Name: "Mistral Large 3", ProviderID: "ollama", ActiveByDefault: false, ContextWindowTokens: 128000, ContextWindowSource: ContextWindowSourceHeuristic},
}

// OllamaStaticCatalog returns the offline model list for settings UI previews
// without contacting an Ollama endpoint.
func OllamaStaticCatalog() []ModelInfo {
	return ensureFallbackContextWindows(ollamaLocalFallback)
}

// openAICompatFallback is shown when a compatible endpoint has no models yet.
func openAICompatFallback(providerID string) []ModelInfo {
	return []ModelInfo{
		{
			ID:              "_configure",
			Name:            "Save base URL and click Refresh models",
			ProviderID:      providerID,
			ActiveByDefault: false,
		},
	}
}

func (p *OpenAIProvider) Models() []ModelInfo {
	var list []ModelInfo

	switch p.id {
	case "openrouter":
		// Fetch all live models once; mark curated subset as active by default.
		p.modelsOnce.Do(func() {
			fetched := p.fetchDynamicModels(context.Background())
			p.modelsMu.Lock()
			if len(fetched) > 0 {
				for i := range fetched {
					fetched[i].ActiveByDefault = openRouterActiveDefaults[fetched[i].ID]
				}
				p.cachedModels = fetched
			} else {
				// Fallback: static curated list, all active
				fallback := []ModelInfo{
					{ID: "openai/gpt-4o", Name: "OpenAI: GPT-4o", ProviderID: "openrouter", ActiveByDefault: true},
					{ID: "openai/gpt-4.1", Name: "OpenAI: GPT-4.1", ProviderID: "openrouter", ActiveByDefault: true},
					{ID: "openai/o4-mini", Name: "OpenAI: o4 Mini", ProviderID: "openrouter", ActiveByDefault: true},
					{ID: "google/gemini-2.5-pro", Name: "Google: Gemini 2.5 Pro", ProviderID: "openrouter", ActiveByDefault: true},
					{ID: "google/gemini-2.5-flash", Name: "Google: Gemini 2.5 Flash", ProviderID: "openrouter", ActiveByDefault: true},
					{ID: "deepseek/deepseek-r1", Name: "DeepSeek: R1", ProviderID: "openrouter", ActiveByDefault: true},
					{ID: "deepseek/deepseek-chat", Name: "DeepSeek: Chat", ProviderID: "openrouter", ActiveByDefault: true},
					{ID: "qwen/qwen3-max", Name: "Qwen: Qwen3 Max", ProviderID: "openrouter", ActiveByDefault: false},
					{ID: "moonshotai/kimi-k2", Name: "Moonshot: Kimi K2", ProviderID: "openrouter", ActiveByDefault: false},
					{ID: "x-ai/grok-4", Name: "xAI: Grok 4", ProviderID: "openrouter", ActiveByDefault: false},
					{ID: "meta-llama/llama-3.3-70b-instruct", Name: "Meta: Llama 3.3 70B Instruct", ProviderID: "openrouter", ActiveByDefault: false},
					{ID: "meta-llama/llama-4-maverick", Name: "Meta: Llama 4 Maverick", ProviderID: "openrouter", ActiveByDefault: false},
					{ID: "mistralai/mistral-large-2411", Name: "Mistral: Large", ProviderID: "openrouter", ActiveByDefault: false},
				}
				for i := range fallback {
					EnrichModelContextWindow(&fallback[i])
				}
				p.cachedModels = fallback
			}
			p.modelsMu.Unlock()
		})
		p.modelsMu.Lock()
		list = p.cachedModels
		p.modelsMu.Unlock()

	case "ollama":
		if strings.TrimSpace(p.baseURL) == "" {
			return ensureFallbackContextWindows(append([]ModelInfo(nil), ollamaLocalFallback...))
		}
		// Always fetch live from /v1/models (works for both local and cloud endpoints).
		// Local: reflects what the user has actually pulled; all enabled.
		// Cloud: mark curated subset active; rest disabled.
		p.modelsOnce.Do(func() {
			fetched := p.fetchDynamicModels(context.Background())
			p.modelsMu.Lock()
			if len(fetched) > 0 {
				for i := range fetched {
					if isCloudURL(p.baseURL) {
						// For cloud Ollama keep only a few active by default
						fetched[i].ActiveByDefault = false
					} else {
						// Local: user explicitly pulled these — all active
						fetched[i].ActiveByDefault = true
					}
				}
				p.cachedModels = fetched
			} else if isCloudURL(p.baseURL) {
				p.cachedModels = ensureFallbackContextWindows(ollamaCloudFallback)
			} else {
				p.cachedModels = ensureFallbackContextWindows(ollamaLocalFallback)
			}
			p.modelsMu.Unlock()
		})
		p.modelsMu.Lock()
		list = p.cachedModels
		p.modelsMu.Unlock()

	case "openai_compat":
		p.modelsOnce.Do(func() {
			fetched := p.fetchDynamicModels(context.Background())
			p.modelsMu.Lock()
			if len(fetched) > 0 {
				for i := range fetched {
					fetched[i].ActiveByDefault = true
				}
				p.cachedModels = fetched
			} else {
				p.cachedModels = openAICompatFallback(p.id)
			}
			p.modelsMu.Unlock()
		})
		p.modelsMu.Lock()
		list = p.cachedModels
		p.modelsMu.Unlock()

	default:
		if IsCustomProviderID(p.id) {
			p.modelsOnce.Do(func() {
				fetched := p.fetchDynamicModels(context.Background())
				p.modelsMu.Lock()
				if len(fetched) > 0 {
					for i := range fetched {
						fetched[i].ActiveByDefault = true
					}
					p.cachedModels = fetched
				} else {
					p.cachedModels = openAICompatFallback(p.id)
				}
				p.modelsMu.Unlock()
			})
			p.modelsMu.Lock()
			list = p.cachedModels
			p.modelsMu.Unlock()
			break
		}
		// openai static catalog
		list = make([]ModelInfo, 0, len(OpenAIModels))
		for _, m := range OpenAIModels {
			list = append(list, annotateCatalogModel(m, "openai", p.model))
		}
	}

	for i := range list {
		if list[i].ID == p.model {
			list[i].Default = true
		}
	}
	return list
}

func (p *OpenAIProvider) StreamChat(ctx context.Context, req StreamRequest) (<-chan StreamEvent, error) {
	model := req.Model
	if model == "" {
		model = p.model
	}

	messages := make([]oaiMessage, 0, len(req.Messages)+4)
	messages = appendOpenAISystemMessages(messages, req, p.id, p.presetType)
	cacheEnabled := req.CacheControl != nil && req.CacheControl.Enabled &&
		p.presetType != WireOllama
	// OpenAI-compatible APIs reject images inside a tool result. Buffer any
	// images attached to tool results and emit them as a follow-up user message
	// once all of the turn's consecutive tool messages have been appended.
	var pendingImages []MessageImage
	flushImages := func() {
		if len(pendingImages) == 0 {
			return
		}
		parts := []any{map[string]any{
			"type": "text",
			"text": "Rendered image(s) for the preceding tool result:",
		}}
		for _, img := range pendingImages {
			parts = append(parts, map[string]any{
				"type": "image_url",
				"image_url": map[string]any{
					"url": fmt.Sprintf("data:%s;base64,%s", img.MediaType, img.Data),
				},
			})
		}
		messages = append(messages, oaiMessage{Role: "user", Content: parts})
		pendingImages = nil
	}

	for _, m := range req.Messages {
		// A non-tool message ends the run of tool results; flush buffered images first.
		if m.ToolCallID == "" {
			flushImages()
		}

		// Safety: skip malformed tool messages that lack a tool_call_id.
		// Some compaction paths may orphan a tool result when its companion
		// assistant tool_calls are removed; sending role=tool without the id
		// causes a 400 from strict providers (e.g. custom/mimo).
		if m.Role == "tool" && m.ToolCallID == "" {
			slog.Warn("skipping tool message with empty tool_call_id",
				"provider", p.id, "name", m.Name)
			continue
		}

		msg := oaiMessage{Role: m.Role}

		if m.ToolCallID != "" {
			// Tool result message: role=tool, content=output, tool_call_id, name
			msg.ToolCallID = m.ToolCallID
			// ✅ Ollama 兼容性: 某些版本不支持 name 字段
			if p.id != "ollama" || m.Name != "" {
				msg.Name = m.Name
			}
			var content any
			if err := json.Unmarshal(m.Content, &content); err != nil {
				content = string(m.Content)
			}
			msg.Content = content
			if len(m.Images) > 0 {
				pendingImages = append(pendingImages, m.Images...)
			}
		} else if len(m.ToolCalls) > 0 {
			// Assistant message with tool calls
			msg.ToolCalls = m.ToolCalls
			if len(m.Content) > 0 {
				var content any
				if err := json.Unmarshal(m.Content, &content); err != nil {
					msg.Content = string(m.Content)
				} else {
					msg.Content = content
				}
			} else {
				// OpenAI requires content to be null (not omitted) when only tool calls
				msg.Content = nil
			}
		} else if len(m.Images) > 0 {
			// Plain message with image attachments (e.g. a capability probe or a
			// user-supplied image): content is an array of text + image_url parts.
			var text string
			json.Unmarshal(m.Content, &text)
			parts := []any{}
			if text != "" {
				parts = append(parts, map[string]any{"type": "text", "text": text})
			}
			for _, img := range m.Images {
				parts = append(parts, map[string]any{
					"type": "image_url",
					"image_url": map[string]any{
						"url": fmt.Sprintf("data:%s;base64,%s", img.MediaType, img.Data),
					},
				})
			}
			msg.Content = parts
		} else {
			var content any
			if err := json.Unmarshal(m.Content, &content); err != nil {
				content = string(m.Content)
			}
			msg.Content = content
		}
		messages = append(messages, msg)
	}
	// Flush any images from a trailing run of tool results (e.g. the current turn).
	flushImages()

	// Prefix-accumulation: mark the last assembled message (after image flush).
	if cacheEnabled && req.CacheControl != nil && req.CacheControl.BreakpointMessages && len(messages) > 0 {
		messages[len(messages)-1].CacheControl = &oaiCacheControl{Type: "ephemeral"}
	}

	tools := make([]oaiTool, 0, len(req.Tools))
	cacheTools := req.CacheControl != nil && req.CacheControl.Enabled &&
		p.presetType != WireOllama
	for i, t := range req.Tools {
		toolDef := oaiTool{
			Type: "function",
			Function: oaiFunction{
				Name:        t.Name,
				Description: t.Description,
				Parameters:  t.Parameters,
			},
		}
		if cacheTools && i == len(req.Tools)-1 {
			toolDef.CacheControl = &oaiCacheControl{Type: "ephemeral"}
		}
		tools = append(tools, toolDef)
	}

	body := oaiRequest{
		Model:            model,
		Messages:         messages,
		Tools:            tools,
		Stream:           true,
		Temperature:      req.Temperature,
		FrequencyPenalty: req.FrequencyPenalty,
		PresencePenalty:  req.PresencePenalty,
	}
	if req.MaxTokens > 0 {
		applyOpenAIOutputLimit(&body, p.presetType, WireTypeFor(p.presetType), req.MaxTokens)
	}
	if req.ReasoningMode != "" {
		applyOpenAIReasoning(&body, p.presetType, WireTypeFor(p.presetType), req.ReasoningMode)
	}
	if req.SessionID != "" && p.presetType != "ollama" && p.presetType != WireOllama && p.id != "ollama" {
		body.Metadata = map[string]string{"session_id": req.SessionID}
	}
	// stream_options.include_usage is supported by OpenAI, OpenRouter, and Ollama (v0.5+).
	// The final chunk will contain a usage object alongside an empty choices array.
	// ✅ 修复: Ollama 旧版本不支持 stream_options,需要排除
	if p.presetType != "ollama" && p.presetType != WireOllama && p.id != "ollama" {
		body.StreamOptions = &oaiStreamOptions{IncludeUsage: true}
	}

	ApplyBuiltinSamplingToRequest(&req)
	// Re-apply typed sampling after ApplyBuiltinSamplingToRequest may have updated req.
	body.Temperature = req.Temperature
	body.FrequencyPenalty = req.FrequencyPenalty
	body.PresencePenalty = req.PresencePenalty

	jsonBody, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}
	jsonBody, err = MergeRequestBody(jsonBody, req.RequestParams)
	if err != nil {
		return nil, fmt.Errorf("merge request params: %w", err)
	}

	url := strings.TrimRight(p.baseURL, "/") + "/chat/completions"
	slog.Debug("streaming chat request",
		"provider", p.id,
		"model", model,
		"url", url,
		"body_bytes", len(jsonBody),
		"kv_cache", DescribeKVCacheStatus(req, p.presetType, p.id),
	)
	httpReq, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(jsonBody))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	httpReq.ContentLength = int64(len(jsonBody))

	httpReq.Header.Set("Content-Type", "application/json")
	if p.apiKey != "" {
		token := p.apiKey
		if !strings.Contains(token, " ") {
			token = "Bearer " + token
		}
		httpReq.Header.Set("Authorization", token)
	}
	if p.id == "openrouter" {
		httpReq.Header.Set("HTTP-Referer", "https://minicode.xyz")
		httpReq.Header.Set("X-Title", "minicode")
	}

	client := &http.Client{Timeout: 600 * time.Second}

	var resp *http.Response
	const maxHTTPRetries = 10
	for attempt := 0; ; attempt++ {
		var reqErr error
		resp, reqErr = client.Do(httpReq)
		if reqErr != nil {
			slog.Error("send request failed",
				"provider", p.id,
				"model", model,
				"url", url,
				"err", reqErr,
			)
			return nil, fmt.Errorf("send request: %w", reqErr)
		}
		shouldRetry := false
		if attempt < maxHTTPRetries {
			if resp.StatusCode == http.StatusTooManyRequests {
				shouldRetry = true
			} else if resp.StatusCode == http.StatusBadRequest {
				// Read body once so we can decide whether to retry.
				bodyBytes, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				if strings.Contains(string(bodyBytes), "failed to read request body") {
					slog.Warn("transient request body error, retrying", "provider", p.id, "attempt", attempt+1)
					shouldRetry = true
				}
				// Always reconstruct resp.Body so the generic error path can log it.
				resp = &http.Response{StatusCode: resp.StatusCode, Body: io.NopCloser(bytes.NewReader(bodyBytes))}
			}
		}
		if !shouldRetry {
			break
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		// Exponential backoff 5s → … → 30s (capped at 30s).
		delay := httpBackoff(attempt + 1)
		slog.Debug("retrying request", "provider", p.id, "attempt", attempt+1, "status", resp.StatusCode, "delay", delay)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay):
		}
		httpReq, err = http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(jsonBody))
		if err != nil {
			return nil, fmt.Errorf("create retry request: %w", err)
		}
		httpReq.ContentLength = int64(len(jsonBody))
		httpReq.Header.Set("Content-Type", "application/json")
		if p.apiKey != "" {
			token := p.apiKey
			if !strings.Contains(token, " ") {
				token = "Bearer " + token
			}
			httpReq.Header.Set("Authorization", token)
		}
		if p.id == "openrouter" {
			httpReq.Header.Set("HTTP-Referer", "https://minicode.xyz")
			httpReq.Header.Set("X-Title", "minicode")
		}
	}

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		// 400/500 类错误时仅打印响应详情，避免泄露输入内容
		if resp.StatusCode >= 400 {
			slog.Error("API request failed",
				"provider", p.id,
				"model", model,
				"url", url,
				"status", resp.StatusCode,
				"response_body", string(body),
			)
		}
		return nil, fmt.Errorf("%s API error %d: %s", p.id, resp.StatusCode, string(body))
	}
	slog.Debug("stream connected", "provider", p.id, "model", model)

	ch := make(chan StreamEvent, 256)
	go p.streamEvents(resp.Body, ch)
	return ch, nil
}

func (p *OpenAIProvider) streamEvents(body io.ReadCloser, ch chan<- StreamEvent) {
	defer body.Close()
	defer close(ch)

	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	// Track active tool calls by index so we can match deltas
	activeToolCalls := make(map[int]string) // index -> callID
	// Some OpenAI-compatible providers resend the tool call id/name in later
	// chunks. Treat such chunks as deltas instead of starting the call again.
	seenToolCallIDs := make(map[string]int) // callID -> active index
	seenStarts := make(map[int]struct{})    // active index -> start already emitted

	// pendingNameCalls tracks tool calls whose start event was deferred because
	// the function name was not present in the first delta chunk (some providers
	// split the name across multiple chunks or omit it initially).
	type pendingName struct {
		callID  string
		name    string
		input   []byte
		started bool // true once EventToolCallStart has been emitted
	}
	pendingNameCalls := make(map[int]*pendingName)
	flushPendingName := func(index int) {
		pn, ok := pendingNameCalls[index]
		if !ok || pn.started || pn.name == "" {
			return
		}
		pn.started = true
		ch <- StreamEvent{
			Type:       EventToolCallStart,
			ToolCallID: pn.callID,
			ToolName:   pn.name,
			ToolInput:  pn.input,
		}
	}
	flushAllPendingNames := func() {
		for idx, pn := range pendingNameCalls {
			if !pn.started {
				pn.started = true
				ch <- StreamEvent{
					Type:       EventToolCallStart,
					ToolCallID: pn.callID,
					ToolName:   pn.name,
					ToolInput:  pn.input,
				}
			}
			_ = idx
		}
	}
	finishSent := false
	sseEvents := 0 // count of successfully parsed SSE data chunks for diagnostics
	emitFinish := func(reason string) {
		if finishSent {
			return
		}
		finishSent = true
		ch <- StreamEvent{Type: EventFinish, FinishReason: &reason}
	}

	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		data := strings.TrimPrefix(line, "data: ")
		if data == "[DONE]" {
			break
		}

		var evt oaiStreamResponse
		if err := json.Unmarshal([]byte(data), &evt); err != nil {
			continue
		}
		sseEvents++

		// Usage chunks (with stream_options.include_usage) typically arrive
		// in the final SSE chunk and may have zero choices. Surface them as
		// a separate event before the stream closes.
		if evt.Usage != nil {
			usage := &TokenUsage{
				InputTokens:  evt.Usage.PromptTokens,
				OutputTokens: evt.Usage.CompletionTokens,
			}
			if evt.Usage.PromptTokensDetails != nil {
				usage.CacheReadTokens = evt.Usage.PromptTokensDetails.CachedTokens
			}
			if evt.Usage.CompletionTokensDetails != nil {
				usage.ReasoningTokens = evt.Usage.CompletionTokensDetails.ReasoningTokens
			}
			ch <- StreamEvent{Type: EventUsage, Usage: usage}
		}

		if len(evt.Choices) == 0 {
			continue
		}

		choice := evt.Choices[0]
		delta := choice.Delta

		if delta == nil {
			if choice.FinishReason != nil && *choice.FinishReason != "" {
				emitFinish(*choice.FinishReason)
			}
			continue
		}

		if delta.Content != "" {
			ch <- StreamEvent{Type: EventTextDelta, Text: delta.Content}
		}

		if len(delta.ToolCalls) > 0 {
			for _, tc := range delta.ToolCalls {
				// Normalize a repeated id to its first-seen index. Providers such as
				// MiMo may resend id/name/arguments in a later chunk; this must stay
				// one logical call rather than producing a duplicate execution.
				index := tc.Index
				// rawID is whether THIS chunk itself carried a non-empty id, before
				// tc.ID is resolved/synthesized below. It must be used (not the
				// resolved tc.ID) to detect a true resend further down: every
				// id-less continuation chunk also resolves tc.ID to the active
				// call's id via activeToolCalls, so checking the resolved value
				// would make every normal incremental argument chunk look like a
				// resend of the same id and silently drop it.
				rawID := tc.ID
				// justRegistered is true when this exact chunk is what created
				// pendingNameCalls[index] below (this call's first-ever chunk).
				// In that case pn.input is seeded from this same chunk's
				// arguments, so if this chunk also carries the name, flushing
				// it a few lines down already emits those arguments as part of
				// the Start event — reprocessing them again afterwards would
				// double them up.
				justRegistered := false
				if tc.ID == "" {
					if _, seen := activeToolCalls[index]; !seen {
						// Some OpenAI-compatible providers never send a tool_call
						// id at all, not even on this call's first chunk. Without
						// one, this index is never registered below, tc.ID stays
						// empty for every chunk of this call, and the
						// `tc.ID == ""` bailout further down silently discards
						// the whole call — no Start event, no name, no
						// arguments, nothing ever reaches the agent loop.
						// Synthesize a stable id so later chunks for this index
						// still correlate back to the same call.
						tc.ID = "call_" + string(id.NewPartID())
					}
				}
				if tc.ID != "" {
					if firstIndex, ok := seenToolCallIDs[tc.ID]; ok {
						index = firstIndex
					} else {
						seenToolCallIDs[tc.ID] = tc.Index
						activeToolCalls[tc.Index] = tc.ID
						justRegistered = true
						if tc.Function.Name == "" {
							pendingNameCalls[tc.Index] = &pendingName{
								callID: tc.ID,
								input:  []byte(tc.Function.Arguments),
							}
						} else {
							pendingNameCalls[tc.Index] = &pendingName{
								callID:  tc.ID,
								name:    tc.Function.Name,
								input:   []byte(tc.Function.Arguments),
								started: false,
							}
						}
					}
				} else {
					tc.ID = activeToolCalls[index]
				}

				// Check if this delta carries the function name for a pending call.
				if tc.Function.Name != "" {
					if pn, ok := pendingNameCalls[index]; ok && !pn.started {
						pn.name = tc.Function.Name
						flushPendingName(index)
						if justRegistered {
							// This chunk's own arguments were already folded into
							// pn.input at registration above and just went out as
							// part of the Start event — don't fall through to the
							// argument-handling code below, or they'd be emitted
							// a second time as a duplicate delta.
							continue
						}
					}
				}
				if tc.Function.Arguments == "" {
					continue
				}

				// A first complete chunk may include name + arguments together; emit
				// start only once, then append arguments through the normal delta path.
				if pn, ok := pendingNameCalls[index]; ok {
					if pn.started {
						// The id/name was already emitted by the first complete chunk;
						// providers may resend the same arguments with that id. Keep
						// one logical call and ignore the duplicated argument chunk.
						// Use rawID (not the resolved tc.ID) so a normal id-less
						// continuation chunk isn't mistaken for a resend.
						if rawID != "" && pn.callID == rawID {
							continue
						}
						// Normal incremental continuation for an already-started
						// call. Emit directly as a delta here — falling through to
						// the seenStarts check below would re-emit this as a
						// second, name-less EventToolCallStart (seenStarts is never
						// set by flushPendingName), duplicating the tool call and
						// truncating its accumulated arguments.
						ch <- StreamEvent{
							Type:       EventToolCallDelta,
							ToolCallID: pn.callID,
							ToolInput:  []byte(tc.Function.Arguments),
						}
						continue
					} else {
						if pn.name == "" {
							pn.name = tc.Function.Name
						}
						pn.input = append(pn.input, []byte(tc.Function.Arguments)...)
						if pn.name != "" {
							flushPendingName(index)
							seenStarts[index] = struct{}{}
						}
						continue
					}
				}
				if tc.ID == "" {
					continue
				}
				if _, started := seenStarts[index]; !started {
					ch <- StreamEvent{
						Type:       EventToolCallStart,
						ToolCallID: tc.ID,
						ToolName:   tc.Function.Name,
						ToolInput:  []byte(tc.Function.Arguments),
					}
					seenStarts[index] = struct{}{}
					continue
				}
				ch <- StreamEvent{
					Type:       EventToolCallDelta,
					ToolCallID: tc.ID,
					ToolInput:  []byte(tc.Function.Arguments),
				}
			}
		}

		if delta.ReasoningContent != "" {
			ch <- StreamEvent{Type: EventReasoning, Text: delta.ReasoningContent}
		}
		if delta.Reasoning != "" {
			ch <- StreamEvent{Type: EventReasoning, Text: delta.Reasoning}
		}
		if delta.Thinking != "" {
			ch <- StreamEvent{Type: EventReasoning, Text: delta.Thinking}
		}

		if choice.FinishReason != nil && *choice.FinishReason != "" {
			emitFinish(*choice.FinishReason)
		}
	}

	// Flush any pending tool calls whose name never arrived — emit them
	// with whatever name we have (may be empty; the loop layer's
	// convertMessages will skip empty-name tool_calls on the next request).
	flushAllPendingNames()

	if err := scanner.Err(); err != nil {
		ch <- StreamEvent{Type: EventError, Error: fmt.Sprintf("stream read error after %d sse events: %v", sseEvents, err)}
		return
	}
	// Some providers (Ollama, OpenRouter routes) close with [DONE] but omit finish_reason.
	if !finishSent {
		emitFinish("stop")
	}
}

func appendOpenAISystemMessages(messages []oaiMessage, req StreamRequest, providerID string, presetType string) []oaiMessage {
	// ✅ 所有 OpenAI 兼容接口都强制启用 cache_control，仅排除明确不支持的 provider
	// 排除: ollama (不支持 cache_control，返回 400)
	cacheEnabled := false
	if req.CacheControl != nil && req.CacheControl.Enabled {
		// ✅ 所有 OpenAI 兼容接口都启用 cache_control，仅排除不支持的 provider
		// 排除列表: Ollama (不支持 cache_control 字段，会返回 400)
		if presetType != WireOllama {
			cacheEnabled = true
		}
	}

	if req.BaseSystem != "" {
		msg := oaiMessage{Role: "system", Content: req.BaseSystem}
		if cacheEnabled {
			msg.CacheControl = &oaiCacheControl{Type: "ephemeral"}
		}
		messages = append(messages, msg)
	} else if len(req.System) > 0 {
		msg := oaiMessage{Role: "system", Content: strings.Join(req.System, "\n\n")}
		if cacheEnabled {
			msg.CacheControl = &oaiCacheControl{Type: "ephemeral"}
		}
		messages = append(messages, msg)
	}
	// L1 (SessionSummary) is dynamic — intentionally not cached.
	if req.SessionSummary != "" {
		messages = append(messages, oaiMessage{Role: "system", Content: req.SessionSummary})
	}
	return messages
}

// OpenAI API types

type oaiRequest struct {
	Model               string              `json:"model"`
	Messages            []oaiMessage        `json:"messages"`
	Tools               []oaiTool           `json:"tools,omitempty"`
	Stream              bool                `json:"stream"`
	StreamOptions       *oaiStreamOptions   `json:"stream_options,omitempty"`
	Temperature         float64             `json:"temperature,omitempty"`
	MaxTokens           int                 `json:"max_tokens,omitempty"`
	MaxCompletionTokens int                 `json:"max_completion_tokens,omitempty"`
	Metadata            map[string]string   `json:"metadata,omitempty"`
	Reasoning           *oaiReasoningEffort `json:"reasoning,omitempty"`
	ReasoningEffort     *string             `json:"reasoning_effort,omitempty"`
	EnableThinking      *bool               `json:"enable_thinking,omitempty"`
	Thinking            *oaiThinkingType    `json:"thinking,omitempty"`
	// FrequencyPenalty penalizes tokens based on their frequency in the text so far.
	// Range: -2.0 to 2.0. Higher values reduce repetition.
	FrequencyPenalty float64 `json:"frequency_penalty,omitempty"`
	// PresencePenalty penalizes tokens based on whether they appear in the text so far.
	// Range: -2.0 to 2.0. Higher values encourage topic diversity.
	PresencePenalty float64 `json:"presence_penalty,omitempty"`
}

type oaiStreamOptions struct {
	IncludeUsage bool `json:"include_usage,omitempty"`
}

type oaiMessage struct {
	Role       string          `json:"role"`
	Content    any             `json:"content,omitempty"`
	ToolCalls  json.RawMessage `json:"tool_calls,omitempty"`
	ToolCallID string          `json:"tool_call_id,omitempty"`
	Name       string          `json:"name,omitempty"`
	// ✅ P1新增: CacheControl支持KV Cache
	CacheControl *oaiCacheControl `json:"cache_control,omitempty"`
}

// oaiCacheControl P1新增: OpenAI cache_control标记
type oaiCacheControl struct {
	Type string `json:"type"` // "ephemeral"
}

type oaiTool struct {
	Type         string           `json:"type"`
	Function     oaiFunction      `json:"function"`
	CacheControl *oaiCacheControl `json:"cache_control,omitempty"`
}

type oaiFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

type oaiStreamResponse struct {
	ID      string      `json:"id,omitempty"`
	Choices []oaiChoice `json:"choices"`
	Usage   *oaiUsage   `json:"usage,omitempty"`
}

type oaiUsage struct {
	PromptTokens            int                        `json:"prompt_tokens"`
	CompletionTokens        int                        `json:"completion_tokens"`
	TotalTokens             int                        `json:"total_tokens"`
	PromptTokensDetails     *oaiPromptTokensDetails    `json:"prompt_tokens_details,omitempty"`
	CompletionTokensDetails *oaiCompletionTokenDetails `json:"completion_tokens_details,omitempty"`
}

type oaiPromptTokensDetails struct {
	CachedTokens int `json:"cached_tokens"`
}

type oaiCompletionTokenDetails struct {
	ReasoningTokens int `json:"reasoning_tokens"`
}

type oaiChoice struct {
	Index        int       `json:"index"`
	Delta        *oaiDelta `json:"delta,omitempty"`
	FinishReason *string   `json:"finish_reason,omitempty"`
}

type oaiDelta struct {
	Role             string             `json:"role,omitempty"`
	Content          string             `json:"content,omitempty"`
	ToolCalls        []oaiToolCallDelta `json:"tool_calls,omitempty"`
	ReasoningContent string             `json:"reasoning_content,omitempty"`
	Reasoning        string             `json:"reasoning,omitempty"`
	Thinking         string             `json:"thinking,omitempty"`
}

type oaiToolCallDelta struct {
	Index    int              `json:"index"`
	ID       string           `json:"id,omitempty"`
	Type     string           `json:"type,omitempty"`
	Function oaiFunctionDelta `json:"function"`
}

type oaiFunctionDelta struct {
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments,omitempty"`
}

// httpBackoff returns exponential backoff duration for HTTP retries: 5s → … → 30s capped.
func httpBackoff(attempt int) time.Duration {
	base := 5 * time.Second
	maxDur := 30 * time.Second
	d := base * time.Duration(1<<max(0, attempt-1))
	if d > maxDur {
		d = maxDur
	}
	return d
}
