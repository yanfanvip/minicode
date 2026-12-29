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
	"sync/atomic"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/id"
)

// OpenAIProvider implements Provider for the OpenAI Chat Completions API.
// Also used for OpenRouter and any OpenAI-compatible endpoint (same API
// format, different base URL).
type OpenAIProvider struct {
	id         string
	apiKey     string
	model      string
	baseURL    string
	presetType string // stored provider_type from DB (preset id or wire type)

	// cachedModels caches models fetched from /v1/models for dynamic providers.
	// Nil means not yet fetched; empty slice means fetched but none found.
	cachedModels []ModelInfo
	modelsOnce   sync.Once
	modelsMu     sync.Mutex

	// reasoningFallback is the learned reasoning-parameter format level:
	// 0 = as configured, 1 = reasoning_effort string only, 2 = omit all
	// thinking/reasoning fields. Raised when the endpoint rejects a reasoning
	// parameter (e.g. OpenAI official API rejecting the `reasoning` object).
	reasoningFallback atomic.Int32

	// paramPolicy is the per-provider request body parameter policy
	// (drop/override wire fields for endpoints that reject them). Applied
	// after RequestParams so it always has the final say.
	paramPolicy *ParamPolicy

	// reasoningContext is the tri-state "echo thinking content into request
	// context" control (ReasoningContextAuto/On/Off). Empty means auto.
	reasoningContext string

	// reasoningContentSuppressed 记录端点已明确拒绝 message 级
	// reasoning_content 字段（严格校验/passthrough 网关），置位后不再回传，
	// 避免每个请求都先撞一次 400。
	reasoningContentSuppressed atomic.Bool
}

// suppressReasoningContent 在端点拒绝该 message 字段后停止回传思考内容。
// 返回 true 表示本次是第一次置位（调用方据此重建请求体重发一次）。
func (p *OpenAIProvider) suppressReasoningContent() bool {
	return p.reasoningContentSuppressed.CompareAndSwap(false, true)
}

// stripReasoningContent 清掉已组装消息里的 reasoning_content 字段（严格端点
// 报「未知字段」后必须连同本次请求一起修正，否则第一次重发还会被拒）。
func stripReasoningContent(messages []oaiMessage) {
	for i := range messages {
		messages[i].ReasoningContent = nil
	}
}

// SetParamPolicy installs the provider-level request body parameter policy.
func (p *OpenAIProvider) SetParamPolicy(policy *ParamPolicy) {
	p.paramPolicy = policy
}

// SetReasoningContext installs the provider-level thinking-content replay
// control ("auto" | "on" | "off"; empty resets to auto).
func (p *OpenAIProvider) SetReasoningContext(mode string) {
	p.reasoningContext = mode
}

// finalizeBody merges model-level RequestParams and then applies the
// provider-level ParamPolicy (which may drop or override any key).
func (p *OpenAIProvider) finalizeBody(jsonBody []byte, params map[string]any) ([]byte, error) {
	jsonBody, err := MergeRequestBody(jsonBody, params)
	if err != nil {
		return nil, err
	}
	return ApplyParamPolicy(jsonBody, p.paramPolicy)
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
	p.setAuthHeader(httpReq.Header)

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
// providerID must be "openai" or "openrouter".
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
	case "openai_compat":
		p = NewCompatibleProvider("openai_compat", apiKey, baseURL, WireOpenAICompat)
	default:
		if IsCustomProviderID(providerID) {
			p = NewCompatibleProvider(providerID, apiKey, baseURL, WireOpenAICompat)
		} else {
			return nil, fmt.Errorf("unknown embed provider %q; must be openai, openrouter, openai_compat, custom/<name>, or local", providerID)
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

func (p *OpenAIProvider) ID() string { return p.id }

// setAuthHeader sets the Authorization header from p.apiKey, adding a
// "Bearer " prefix unless the key already looks like a full header value
// (contains a space, e.g. a caller-supplied "Bearer xyz" or a custom scheme).
// No-op if apiKey is empty.
func (p *OpenAIProvider) setAuthHeader(header http.Header) {
	if p.apiKey == "" {
		return
	}
	token := p.apiKey
	if !strings.Contains(token, " ") {
		token = "Bearer " + token
	}
	header.Set("Authorization", token)
}

// UserAgent 上报给 OpenCode Console 的客户端标识。官方要求使用自有
// User-Agent（而非 Go 默认的 Go-http-client），以便识别合法 coding agent
// 流量；版本号由 cli.SetVersion 启动时注入（minicode/x.y.z）。
var UserAgent = "minicode"

// SetUserAgent 由 cli 在启动时注入带版本的 User-Agent。
func SetUserAgent(v string) {
	if strings.TrimSpace(v) != "" {
		UserAgent = v
	}
}

// openCodeSessionFallback 是 StreamRequest.SessionID 缺失时的稳定兜底值：
// OpenCode Go 端点强制要求 x-opencode-session（缺则 400 MissingSessionID），
// 摘要/图片描述等辅助请求不带会话上下文，用固定值保证请求可用。
const openCodeSessionFallback = "ses_minicode"

// isOpenCodePreset reports whether the stored provider_type targets an
// OpenCode Console endpoint (pay-as-you-go or Go subscription).
func isOpenCodePreset(presetType string) bool {
	switch presetType {
	case "opencode", "opencodego":
		return true
	default:
		return false
	}
}

// setOpenCodeHeaders attaches the headers OpenCode requires on top of the
// standard Authorization: x-opencode-session carries the stable conversation
// session id (mandatory on the Go endpoint, cache-routing hint elsewhere)
// and a custom User-Agent identifying this client.
func (p *OpenAIProvider) setOpenCodeHeaders(header http.Header, req StreamRequest) {
	if !isOpenCodePreset(p.presetType) {
		return
	}
	session := strings.TrimSpace(req.SessionID)
	if session == "" {
		session = openCodeSessionFallback
	}
	header.Set("x-opencode-session", session)
	header.Set("User-Agent", UserAgent)
}

// RefreshModels clears the cached model list so the next call to Models()
// will re-fetch from the endpoint (for cloud providers).
// Not safe to call concurrently with Models().
func (p *OpenAIProvider) RefreshModels() {
	p.modelsMu.Lock()
	p.cachedModels = nil
	p.modelsOnce = sync.Once{}
	p.modelsMu.Unlock()
}

// oaiModelsResponse is the response from GET /v1/models (OpenAI-compatible).
type oaiModelsResponse struct {
	Data []oaiModelEntry `json:"data"`
}

type oaiModelEntry struct {
	ID      string `json:"id"`
	Name    string `json:"name"` // populated by OpenRouter, empty for most others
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
	p.setAuthHeader(req.Header)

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

// visionModelHints are substrings of model IDs from known multimodal families.
// Used to infer image support for dynamically-fetched models (e.g. OpenRouter)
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
		// openai static catalog: annotation (context-window resolution etc.)
		// is identical on every call, so compute it once and cache it. Default
		// is intentionally left false here since p.model can change between
		// calls; the loop below derives it fresh each time from a copy.
		p.modelsOnce.Do(func() {
			annotated := make([]ModelInfo, 0, len(OpenAIModels))
			for _, m := range OpenAIModels {
				annotated = append(annotated, annotateCatalogModel(m, "openai", ""))
			}
			p.modelsMu.Lock()
			p.cachedModels = annotated
			p.modelsMu.Unlock()
		})
		p.modelsMu.Lock()
		list = append([]ModelInfo(nil), p.cachedModels...)
		p.modelsMu.Unlock()
	}

	for i := range list {
		if list[i].ID == p.model {
			list[i].Default = true
		}
	}
	return list
}

// applyReasoningCompat applies thinking/reasoning request fields honoring the
// learned fallback level (0 = as configured, 1 = reasoning_effort string only,
// 2 = omit all fields). OpenAI's official endpoint always uses the
// reasoning_effort format since it rejects the `reasoning` object.
func (p *OpenAIProvider) applyReasoningCompat(body *oaiRequest, mode string) {
	switch p.reasoningFallback.Load() {
	case 2:
		clearOpenAIReasoningFields(body)
	case 1:
		applyOpenAIReasoningEffortOnly(body, mode)
	default:
		if isOfficialOpenAIEndpoint(p.id, p.baseURL) {
			applyOpenAIReasoningEffortOnly(body, mode)
		} else {
			applyOpenAIReasoning(body, p.presetType, WireTypeFor(p.presetType), mode)
		}
	}
}

// downgradeReasoning raises the reasoning fallback level after the endpoint
// rejected a reasoning parameter. A rejection of the `reasoning` object (or a
// vendor-specific field) falls back to the reasoning_effort string first; a
// rejection of reasoning_effort itself skips straight to omitting the fields.
// Returns false when already at the lowest level (no retry possible).
func (p *OpenAIProvider) downgradeReasoning(param string) bool {
	cur := p.reasoningFallback.Load()
	next := int32(2)
	if param != "reasoning_effort" && cur == 0 {
		next = 1
	}
	if next <= cur {
		return false
	}
	p.reasoningFallback.Store(next)
	return true
}

// atReasoningFloor reports whether the reasoning fallback already sits at the
// lowest level (all thinking/reasoning request fields omitted). At the floor a
// repeated rejection cannot be fixed by touching those fields, so the retry
// chain stops instead of looping.
func atReasoningFloor(level int32) bool {
	return level >= 2
}

// logSnippet 截断日志里的响应体，避免把整段上游报文写进日志。
func logSnippet(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}

func (p *OpenAIProvider) StreamChat(ctx context.Context, req StreamRequest) (<-chan StreamEvent, error) {
	model := req.Model
	if model == "" {
		model = p.model
	}

	messages := make([]oaiMessage, 0, len(req.Messages)+4)
	messages = appendOpenAISystemMessages(messages, req, p.id, p.presetType)
	// api.openai.com does its own automatic prefix caching and doesn't use
	// (or document) this field — sending it there is dead-weight bytes on
	// every request, so real OpenAI is excluded here.
	cacheEnabled := req.CacheControl != nil && req.CacheControl.Enabled && p.id != "openai"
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
			msg.Name = m.Name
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
		// reasoning_content 历史回传：MiMo/DeepSeek/llama.cpp(Qwen 系模板) 要求
		// assistant 消息（带 tool_calls 时强制）重发思考，否则 400 或推理被
		// 重写进正文（表现为正文重复）。白名单内的 assistant 消息即使本轮
		// 没有思考也显式发送空串——缺字段同样被判违规。严格校验的端点
		// （OpenAI 官方等）对 message 未知字段直接 400，由运行时回撤兜底：
		// 报错点名该字段后置位 reasoningContentSuppressed、剥字段重发，
		// 之后不再回传。提供商可配置「提交思考内容到上下文」（auto/on/off）
		// 强制开启或关闭该回传。
		if rc := reasoningContentFor(m.Role, m.Reasoning, p.presetType, p.reasoningContext, p.reasoningContentSuppressed.Load()); rc != nil {
			msg.ReasoningContent = rc
		}
		messages = append(messages, msg)
	}
	// Flush any images from a trailing run of tool results (e.g. the current turn).
	flushImages()

	// Prefix-accumulation: mark the last assembled message (after image flush).
	// When the agent appended a volatile Session Context tail, mark the message
	// before it instead — otherwise the breakpoint moves with every todo edit.
	if cacheEnabled && req.CacheControl != nil && req.CacheControl.BreakpointMessages && len(messages) > 0 {
		idx := len(messages) - 1
		if req.CacheControl.BreakpointSkipLast && idx > 0 {
			idx--
		}
		messages[idx].CacheControl = &oaiCacheControl{Type: "ephemeral"}
	}

	tools := make([]oaiTool, 0, len(req.Tools))
	cacheTools := req.CacheControl != nil && req.CacheControl.Enabled && p.id != "openai"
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
		p.applyReasoningCompat(&body, req.ReasoningMode)
	}
	if req.SessionID != "" {
		body.Metadata = map[string]string{"session_id": req.SessionID}
	}
	// stream_options.include_usage is supported by OpenAI and OpenRouter; the
	// final chunk will contain a usage object alongside an empty choices array.
	body.StreamOptions = &oaiStreamOptions{IncludeUsage: true}

	ApplyBuiltinSamplingToRequest(&req)
	// Re-apply typed sampling after ApplyBuiltinSamplingToRequest may have updated req.
	body.Temperature = req.Temperature
	body.FrequencyPenalty = req.FrequencyPenalty
	body.PresencePenalty = req.PresencePenalty

	jsonBody, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}
	jsonBody, err = p.finalizeBody(jsonBody, req.RequestParams)
	if err != nil {
		return nil, fmt.Errorf("merge request params: %w", err)
	}

	url := strings.TrimRight(p.baseURL, "/") + "/chat/completions"
	slog.Debug("streaming chat request",
		"provider", p.id,
		"model", model,
		"url", url,
		"body_bytes", len(jsonBody),
		"kv_cache", DescribeKVCacheStatus(req, p.id),
	)
	httpReq, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(jsonBody))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	httpReq.ContentLength = int64(len(jsonBody))

	httpReq.Header.Set("Content-Type", "application/json")
	p.setAuthHeader(httpReq.Header)
	p.setOpenCodeHeaders(httpReq.Header, req)
	if p.id == "openrouter" {
		httpReq.Header.Set("HTTP-Referer", "https://minicode.xyz")
		httpReq.Header.Set("X-Title", "minicode")
	}

	client := &http.Client{Timeout: 600 * time.Second}

	var resp *http.Response
	const maxHTTPRetries = 10
	// rebuildBody 重新序列化请求体（含 RequestParams 与 provider 参数策略），
	// 供降级重试用。
	rebuildBody := func() error {
		raw, buildErr := json.Marshal(body)
		if buildErr != nil {
			return buildErr
		}
		raw, buildErr = p.finalizeBody(raw, req.RequestParams)
		if buildErr != nil {
			return buildErr
		}
		jsonBody = raw
		return nil
	}
	// sniffRetryUsed：5xx 且错误体看不出原因时的一次「原样重发」。推理参数
	// 非法/上游瞬时故障在部分网关上都表现为裸 5xx，裸重发一次既能自愈瞬时
	// 故障，也能通过第二次失败把降级链推进到「不带思考参数」，避免同一种
	// 500 反复打到用户面前。只做一次，防止重试风暴。
	sniffRetryUsed := false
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
			switch {
			case resp.StatusCode == http.StatusTooManyRequests:
				shouldRetry = true
			case reasoningRejectRelevantStatus(resp.StatusCode):
				// Read body once so we can decide whether to retry.
				bodyBytes, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				rebuildNeeded := false
				if strings.Contains(string(bodyBytes), "failed to read request body") {
					slog.Warn("transient request body error, retrying", "provider", p.id, "attempt", attempt+1)
					shouldRetry = true
				} else if req.ReasoningMode != "" {
					// The endpoint rejected a thinking/reasoning parameter
					// (e.g. OpenAI official API rejecting the `reasoning`
					// object, or a llama.cpp/Qwen4 chat template refusing the
					// effort value with 500). Retry with the downgraded format;
					// the level is remembered on the provider so later requests
					// skip the rejected format entirely.
					if param, ok := matchReasoningParamErrorForStatus(resp.StatusCode, bodyBytes); ok && p.downgradeReasoning(param) {
						slog.Warn("reasoning parameter rejected, downgrading request format",
							"provider", p.id, "model", model, "status", resp.StatusCode,
							"param", param, "level", p.reasoningFallback.Load())
						rebuildNeeded = true
					} else if resp.StatusCode >= 500 && !atReasoningFloor(p.reasoningFallback.Load()) {
						if sniffRetryUsed {
							// 第一次原样重发仍失败且错误体没点名原因：把思考参数
							// 整体剥离再试一次（档位取值被上游以不透明 5xx 拒绝时
							// 这是唯一可行的收敛方式）。降级级别记住在 provider 上。
							p.downgradeReasoning("reasoning_effort")
							slog.Warn("endpoint still failing without reason, omitting reasoning params",
								"provider", p.id, "model", model, "status", resp.StatusCode,
								"level", p.reasoningFallback.Load(), "body", logSnippet(string(bodyBytes), 300))
							rebuildNeeded = true
						} else {
							// 错误体看不出原因：可能是上游瞬时故障，也可能是端点用
							// 不透明 5xx 拒绝档位。先原样重发一次（自愈瞬时故障），
							// 只允许一次，避免重试风暴。
							sniffRetryUsed = true
							shouldRetry = true
						}
					}
				}
				// Message 级字段被拒（严格端点不认 reasoning_content）：
				// 剥掉历史里的该字段并记住不再回传，然后重发。
				if !rebuildNeeded && matchReasoningContentFieldError(bodyBytes) {
					if p.suppressReasoningContent() {
						slog.Warn("endpoint rejected reasoning_content message field, disabling replay",
							"provider", p.id, "model", model, "status", resp.StatusCode,
							"body", logSnippet(string(bodyBytes), 300))
						stripReasoningContent(messages)
						rebuildNeeded = true
					}
				}
				if rebuildNeeded {
					clearOpenAIReasoningFields(&body)
					p.applyReasoningCompat(&body, req.ReasoningMode)
					if buildErr := rebuildBody(); buildErr != nil {
						return nil, fmt.Errorf("rebuild request body after reasoning downgrade: %w", buildErr)
					}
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
		// Exponential backoff 5s → … → 30s (capped at 30s). 思考参数降级重发
		// 只是「换一种写法重发同一个请求」（不涉及限流），用 1s 短退避，避免
		// 用户为一次格式修正白等 5 秒以上；真正的限流（429）仍走长退避。
		delay := retryBackoff(attempt+1, resp.StatusCode)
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
		p.setAuthHeader(httpReq.Header)
		p.setOpenCodeHeaders(httpReq.Header, req)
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
	sseEvents := 0        // count of successfully parsed SSE data chunks for diagnostics
	sseParseFailures := 0 // count of data chunks that failed JSON parsing

	// maxSSEJoinBytes bounds the cross-chunk data-line join buffer. A gateway
	// that splits one data line into many fragments accumulates here until the
	// joined line parses; beyond this cap the buffer is dropped and counted as
	// a parse failure instead of growing without bound.
	const maxSSEJoinBytes = 512 * 1024

	emitFinish := func(reason string) {
		if finishSent {
			return
		}
		finishSent = true
		ch <- StreamEvent{Type: EventFinish, FinishReason: &reason}
	}

	// SSE 规范中 `data:` 后的空格是可选的：OpenAI 发 `data: {...}`，部分兼容网关
	// （如 newegg）发 `data:{...}`。两者都必须接受，否则无空格的 chunk 会被整行
	// 丢弃、流式正文全部丢失（界面表现为"无回复"）。
	ssePrefix := []byte("data:")
	sseDone := []byte("[DONE]")
	sawDone := false // whether the provider sent the [DONE] stream terminator
	thinkSplit := &thinkSplitter{}

	// 网关拆行防御：个别网关（尤其代理长 tool_call 参数时）会把一条 data 行按
	// 固定字节长度切成多行，单行 JSON 无法解析。按 SSE 规范只有空行结束一条
	// 事件，所以把解析失败且不以 `{`/`[` 结尾（明显被截断）的 data 行缓存起来，
	// 与下一行 data 拼接后重试。成功解析即清空缓存；解析仍失败则按原逻辑丢弃
	// 并计数，不改变正常流的行为。
	var pendingData []byte

	for scanner.Scan() {
		line := scanner.Bytes()
		if !bytes.HasPrefix(line, ssePrefix) {
			// 心跳/注释行（`: ping`、`event: ping`）等非 data 行：正常跳过；
			// 但空行表示一条 SSE 事件结束，清掉拼接缓存防止跨事件污染。
			if len(bytes.TrimSpace(line)) == 0 {
				pendingData = pendingData[:0]
			}
			continue
		}
		data := bytes.TrimSpace(bytes.TrimPrefix(line, ssePrefix))
		if bytes.Equal(data, sseDone) {
			sawDone = true
			break
		}

		if len(pendingData) > 0 {
			pendingData = append(pendingData, data...)
			data = pendingData
		}

		var evt oaiStreamResponse
		if err := json.Unmarshal(data, &evt); err != nil {
			if len(pendingData) < maxSSEJoinBytes {
				// 可能是被网关拆散的半行，缓存等待下一行 data 拼接重试。
				pendingData = append(pendingData[:0], data...)
				continue
			}
			pendingData = pendingData[:0]
			// 记录解析失败（带原始片段）：静默 continue 会让"整流正文丢失"
			// 无迹可查，界面只剩「无回复」。限首条 + 汇总计数避免刷屏。
			sseParseFailures++
			if sseParseFailures == 1 {
				snippet := string(data)
				if len(snippet) > 300 {
					snippet = snippet[:300] + "..."
				}
				slog.Warn("failed to parse SSE data chunk",
					"provider", p.id, "err", err, "snippet", snippet)
			}
			continue
		}
		pendingData = pendingData[:0]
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
			// 兜底上游 reasoning parser：若 content 残留未剥离的 think 块（思考里含
			// 代码围栏「```」/空行「\n\n」等字符时网关常剥离失败），按 think 标签边界
			// 把思考段转为 EventReasoning、其余为正文；无标签时 thinkSplit 原样把文本
			// 归入 text，行为完全不变。
			rText, tText := thinkSplit.Push(delta.Content)
			if rText != "" {
				ch <- StreamEvent{Type: EventReasoning, Text: rText}
			}
			if tText != "" {
				ch <- StreamEvent{Type: EventTextDelta, Text: tText}
			}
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

	// 流结束，清出 think 切分器缓冲（未闭合 think 块的尾部归思考）。
	if rText, tText := thinkSplit.Flush(); rText != "" {
		ch <- StreamEvent{Type: EventReasoning, Text: rText}
	} else if tText != "" {
		ch <- StreamEvent{Type: EventTextDelta, Text: tText}
	}

	if err := scanner.Err(); err != nil {
		ch <- StreamEvent{Type: EventError, Error: fmt.Sprintf("stream read error after %d sse events: %v", sseEvents, err)}
		return
	}
	// 整条流没有任何可解析的 SSE 事件（响应可能是非 SSE 的 JSON 错误体、
	// HTML 网关页或全部 chunk 解析失败）。此前这里兜底 emitFinish("stop")，
	// 会把"零内容"伪装成正常完成，界面只剩「无回复」且无错误可重试。
	// 改为上报错误：loop 层会按瞬时错误自动重发，持续失败则展示可重试错误。
	if sseEvents == 0 {
		msg := "stream error: provider returned no parseable SSE events"
		if sseParseFailures > 0 {
			msg = fmt.Sprintf("stream error: all %d SSE chunks failed to parse", sseParseFailures)
		}
		ch <- StreamEvent{Type: EventError, Error: msg}
		return
	}
	if sseParseFailures > 0 {
		slog.Warn("SSE stream completed with parse failures",
			"provider", p.id, "parsed", sseEvents, "failed", sseParseFailures)
	}
	// Some providers close with [DONE] but omit finish_reason — that is still a
	// clean end of stream, treat it as a normal "stop".
	// But an EOF without [DONE] AND without finish_reason means the stream was
	// cut mid-response (gateway timeout, server restart, proxy idle-close):
	// the reply is incomplete. Previously this fell back to emitFinish("stop"),
	// disguising the truncation as a normal completion and short-circuiting the
	// loop layer's "stream interrupted" detection — the UI looked like the model
	// simply stopped mid-output with no error. Report a retryable error instead:
	// the loop re-issues the stream when nothing was committed yet, or surfaces
	// a retryable error for already-partial output.
	if !finishSent {
		if sawDone {
			emitFinish("stop")
		} else {
			ch <- StreamEvent{Type: EventError, Error: fmt.Sprintf("stream error: stream truncated after %d sse events before [DONE] or finish_reason (connection closed mid-response)", sseEvents)}
			return
		}
	}
}

func appendOpenAISystemMessages(messages []oaiMessage, req StreamRequest, providerID string, presetType string) []oaiMessage {
	// 所有 OpenAI 兼容接口都启用 cache_control；真正的 api.openai.com 自己做
	// 前缀缓存、不使用也不识别这个字段，发了只是白白增加请求体积。
	cacheEnabled := req.CacheControl != nil && req.CacheControl.Enabled && providerID != "openai"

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
	// ReasoningFormat controls how thinking is returned ("parsed" = structured
	// reasoning field separate from content; Groq/DeepInfra-style gateways).
	// Always "parsed" here so thinking never lands inside the content field.
	ReasoningFormat *string          `json:"reasoning_format,omitempty"`
	EnableThinking  *bool            `json:"enable_thinking,omitempty"`
	Thinking        *oaiThinkingType `json:"thinking,omitempty"`
	// ChatTemplateKwargs is passed through to the server-side chat template
	// (llama.cpp / DashScope-style endpoints), e.g. {"enable_thinking": false}.
	ChatTemplateKwargs map[string]any `json:"chat_template_kwargs,omitempty"`
	// ReasoningBudgetTokens caps thinking length on llama.cpp (0 = end thinking
	// immediately, N > 0 = token budget; only honored for thinking templates).
	ReasoningBudgetTokens *int `json:"reasoning_budget_tokens,omitempty"`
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
	// ReasoningContent is the assistant turn's thinking replayed on history
	// (MiMo/DeepSeek/llama.cpp-Qwen templates require it back; see
	// reasoningHistoryPresets). Pointer so an empty string can be sent
	// explicitly — a missing field is rejected by DeepSeek thinking mode.
	ReasoningContent *string `json:"reasoning_content,omitempty"`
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

// retryBackoff 按失败原因选择退避：限流（429）与瞬时故障沿用 5s 起的指数退避；
// 4xx/5xx 里「换了 payload 重发」的降级重试只需 1s 间隔——它不是在等对方恢复，
// 而是纠正自己的请求格式，长退避只会让用户干等。
func retryBackoff(attempt, status int) time.Duration {
	if status >= 400 && status != http.StatusTooManyRequests {
		return time.Second
	}
	return httpBackoff(attempt)
}
