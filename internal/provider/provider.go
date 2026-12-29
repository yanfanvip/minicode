package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
)

type StreamEventType string

const (
	EventTextDelta     StreamEventType = "text-delta"
	EventToolCallStart StreamEventType = "tool-call-start"
	EventToolCallDelta StreamEventType = "tool-call-delta"
	EventToolCallEnd   StreamEventType = "tool-call-end"
	EventReasoning     StreamEventType = "reasoning"
	EventFinish        StreamEventType = "finish"
	EventUsage         StreamEventType = "usage"
	EventError         StreamEventType = "error"
)

// TokenUsage carries per-message token accounting from a provider.
// Fields are non-zero where the provider reports them.
type TokenUsage struct {
	InputTokens      int `json:"inputTokens,omitempty"`
	OutputTokens     int `json:"outputTokens,omitempty"`
	ReasoningTokens  int `json:"reasoningTokens,omitempty"`
	CacheReadTokens  int `json:"cacheReadTokens,omitempty"`
	CacheWriteTokens int `json:"cacheWriteTokens,omitempty"`
}

type StreamEvent struct {
	Type         StreamEventType `json:"type"`
	Text         string          `json:"text,omitempty"`
	ToolCallID   string          `json:"toolCallId,omitempty"`
	ToolName     string          `json:"toolName,omitempty"`
	ToolInput    json.RawMessage `json:"toolInput,omitempty"`
	FinishReason *string         `json:"finishReason,omitempty"`
	Usage        *TokenUsage     `json:"usage,omitempty"`
	Error        string          `json:"error,omitempty"`
}

type ContentPart struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
}

// MessageImage is an image attached to a message, carried provider-neutrally.
// Data is base64-encoded image bytes; MediaType is e.g. "image/jpeg".
type MessageImage struct {
	MediaType string `json:"mediaType"`
	Data      string `json:"data"`
}

type ModelMessage struct {
	Role       string          `json:"role"`
	Content    json.RawMessage `json:"content,omitempty"`
	ToolCalls  json.RawMessage `json:"tool_calls,omitempty"`
	ToolCallID string          `json:"tool_call_id,omitempty"`
	Name       string          `json:"name,omitempty"`
	// Images carries image attachments for a tool-result message. Providers
	// render these per their API.
	Images []MessageImage `json:"images,omitempty"`
	// Reasoning carries the assistant turn's thinking content for history
	// replay. MiMo/DeepSeek-family APIs require reasoning_content to be sent
	// back on assistant messages (mandatory with tool_calls) or they 400 / fold
	// the thought back into the reply text. Providers decide whether to wire
	// it (OpenAI-compatible sends reasoning_content on allow-listed presets).
	Reasoning string `json:"reasoning_content,omitempty"`
}

type ToolDefinition struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

type StreamRequest struct {
	Model  string   `json:"model"`
	System []string `json:"system"`
	// BaseSystem is the stable agent prompt (L0). Cached separately from summary.
	BaseSystem string `json:"baseSystem,omitempty"`
	// SessionSummary is persisted compaction context (L1). Not merged into BaseSystem.
	SessionSummary string           `json:"sessionSummary,omitempty"`
	Messages       []ModelMessage   `json:"messages"`
	Tools          []ToolDefinition `json:"tools"`
	Temperature    float64          `json:"temperature,omitempty"`
	MaxTokens      int              `json:"maxTokens,omitempty"`
	Abort          context.Context  `json:"-"`

	// SessionID用于会话关联,支持KV Cache
	SessionID string `json:"sessionId,omitempty"`

	// ReasoningMode controls thinking/reasoning for this request only (not persisted).
	ReasoningMode string `json:"reasoningMode,omitempty"` // none | low | medium | high

	// CacheControl用于精确控制缓存策略
	CacheControl *CacheControl `json:"cacheControl,omitempty"`

	// FrequencyPenalty penalizes tokens based on their frequency in the text so far.
	// Range: -2.0 to 2.0. Higher values reduce repetition. Only for OpenAI-compatible providers.
	FrequencyPenalty float64 `json:"frequencyPenalty,omitempty"`

	// PresencePenalty penalizes tokens based on whether they appear in the text so far.
	// Range: -2.0 to 2.0. Higher values encourage topic diversity. Only for OpenAI-compatible providers.
	PresencePenalty float64 `json:"presencePenalty,omitempty"`

	// RequestParams are per-model user overrides (wire-level keys) merged into the
	// provider JSON body after typed fields are marshaled. Reserved core keys are ignored.
	RequestParams map[string]any `json:"requestParams,omitempty"`
}

// CacheControl P1新增: 缓存控制配置
type CacheControl struct {
	Enabled bool `json:"enabled"` // 是否启用缓存
	// BreakpointMessages puts cache_control on the last message (stable prefix accumulation).
	// Default false in zero value; agent loop sets true when Enabled.
	BreakpointMessages bool `json:"breakpointMessages,omitempty"`
	// BreakpointSkipLast marks the second-to-last message instead of the last one.
	// The agent loop sets it when the last message is the volatile Session Context
	// tail, so the breakpoint keeps covering the stable history prefix instead of
	// a message that changes on nearly every step.
	BreakpointSkipLast bool `json:"breakpointSkipLast,omitempty"`
}

type ModelInfo struct {
	ID                    string  `json:"id"`
	Name                  string  `json:"name"`
	ProviderID            string  `json:"providerId"`
	Default               bool    `json:"default"`
	ActiveByDefault       bool    `json:"activeByDefault"`
	InputPricePerM        float64 `json:"inputPricePerM"`
	OutputPricePerM       float64 `json:"outputPricePerM"`
	SupportsImages        bool    `json:"supportsImages"`
	ContextWindowTokens   int     `json:"contextWindowTokens,omitempty"`
	ContextWindowSource   string  `json:"contextWindowSource,omitempty"` // override|provider|catalog|heuristic|default
	ContextWindowProbedAt int64   `json:"contextWindowProbedAt,omitempty"`
}

type Provider interface {
	ID() string
	Models() []ModelInfo
	StreamChat(ctx context.Context, req StreamRequest) (<-chan StreamEvent, error)
}

// Embedder is an optional interface that providers can implement to support
// text embeddings (used for agentic memory semantic recall).
type Embedder interface {
	// Embed returns embedding vectors for the given input strings.
	Embed(ctx context.Context, inputs []string) ([][]float32, error)
	EmbedModel() string
}

// ModelRefresher is an optional interface that providers can implement
// to support dynamic model list refreshing.
type ModelRefresher interface {
	RefreshModels()
}

type Registry struct {
	mu           sync.RWMutex // protects providers
	providers    map[string]Provider
	customModels map[string]string // modelID -> providerID
	customMu     sync.RWMutex
}

func NewRegistry() *Registry {
	return &Registry{
		providers:    make(map[string]Provider),
		customModels: make(map[string]string),
	}
}

func (r *Registry) Register(p Provider) {
	r.mu.Lock()
	r.providers[p.ID()] = p
	r.mu.Unlock()
}

func (r *Registry) Get(id string) Provider {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.providers[id]
}

func (r *Registry) List() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var ids []string
	for id := range r.providers {
		ids = append(ids, id)
	}
	return ids
}

// snapshot returns the registered providers as a slice under a read lock, so
// callers can iterate and call Models() (which may hit the network) without
// holding the registry lock or racing with ReplaceProviders.
func (r *Registry) snapshot() []Provider {
	r.mu.RLock()
	defer r.mu.RUnlock()
	ps := make([]Provider, 0, len(r.providers))
	for _, p := range r.providers {
		ps = append(ps, p)
	}
	return ps
}

func (r *Registry) ListModels() []ModelInfo {
	var models []ModelInfo
	for _, p := range r.snapshot() {
		models = append(models, p.Models()...)
	}
	return models
}

// ModelSupportsImages reports whether the given model accepts image input.
// Unknown models default to false.
func (r *Registry) ModelSupportsImages(modelID string) bool {
	if modelID == "" {
		return false
	}
	for _, p := range r.snapshot() {
		for _, m := range p.Models() {
			if m.ID == modelID {
				return m.SupportsImages
			}
		}
	}
	return false
}

func (r *Registry) RegisterCustomModel(modelID, providerID string) {
	r.customMu.Lock()
	r.customModels[modelID] = providerID
	r.customMu.Unlock()
}

func (r *Registry) UnregisterCustomModel(modelID string) {
	r.customMu.Lock()
	delete(r.customModels, modelID)
	r.customMu.Unlock()
}

func (r *Registry) ResolveProvider(modelID string) Provider {
	// Check custom model routing first
	r.customMu.RLock()
	providerID, customOk := r.customModels[modelID]
	r.customMu.RUnlock()
	if customOk {
		if p := r.Get(providerID); p != nil {
			return p
		}
	}
	ps := r.snapshot()
	// Then check built-in models
	for _, p := range ps {
		for _, m := range p.Models() {
			if m.ID == modelID {
				return p
			}
		}
	}
	// Fallback to first provider
	for _, p := range ps {
		return p
	}
	return nil
}

// NewProviderWithConfig creates a Provider for a custom endpoint from saved credentials.
func NewProviderWithConfig(providerID, apiKey, baseURL string) (Provider, error) {
	if !IsCustomProviderID(providerID) {
		return nil, fmt.Errorf("unknown provider %q; only custom/<name> providers are supported", providerID)
	}
	return NewCustomProvider(providerID, "openai_compat", apiKey, baseURL)
}

// NewCustomProvider creates a user-configured endpoint with an explicit API protocol.
func NewCustomProvider(id, providerType, apiKey, baseURL string) (Provider, error) {
	_, resolvedURL, _ := ResolveProviderConfig(providerType, baseURL, "")
	if resolvedURL == "" {
		return nil, fmt.Errorf("base URL is required for provider %q", providerType)
	}
	pt := providerType
	if pt == "" {
		pt = WireOpenAICompat
	}
	return NewCompatibleProvider(id, apiKey, resolvedURL, pt), nil
}

// LocalEmbedderProvider is the provider ID for the inbuilt, no-dependency
// embedder that runs a sentence-embedding model in-process. It needs no API
// key and no network access. It is the only embedder minicode supports —
// agentic memory embeddings are always produced locally.
const LocalEmbedderProvider = "local"

// NewEmbedder returns the inbuilt local embedder singleton. Prefer
// BuildEmbedder with memory config when embedding settings are available.
func NewEmbedder() Provider {
	return GlobalLocalEmbedder()
}

// RefreshModels clears cached model lists for all providers that support it,
// forcing re-fetch on next Models() call.
func (r *Registry) RefreshModels() {
	for _, p := range r.snapshot() {
		if refresher, ok := p.(ModelRefresher); ok {
			refresher.RefreshModels()
		}
	}
}

// ProviderPriority is the stable order used to choose a default provider when a
// session does not specify a model.
var ProviderPriority = []string{"openai", "openrouter", "openai_compat"}

// Default returns the highest-priority registered provider, or nil if the
// registry has no providers.
func (r *Registry) Default() Provider {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, id := range ProviderPriority {
		if p, ok := r.providers[id]; ok {
			return p
		}
	}
	for _, p := range r.providers {
		return p
	}
	return nil
}

// ReplaceProviders atomically swaps the set of registered providers. Custom
// model routing (RegisterCustomModel) is preserved. Used to apply provider
// credential changes from the settings/onboarding UI without a server restart.
func (r *Registry) ReplaceProviders(providers map[string]Provider) {
	r.mu.Lock()
	r.providers = providers
	r.mu.Unlock()
}
