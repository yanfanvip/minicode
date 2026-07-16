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
)

// AnthropicProvider implements Provider for the Anthropic Messages API.
type AnthropicProvider struct {
	id         string
	apiKey     string
	model      string
	baseURL    string
	presetType string

	cachedModels []ModelInfo
	modelsOnce   sync.Once
	modelsMu     sync.Mutex
}

func NewAnthropicProvider() *AnthropicProvider {
	apiKey := os.Getenv("ANTHROPIC_API_KEY")
	model := os.Getenv("ANTHROPIC_MODEL")
	if model == "" {
		model = "claude-sonnet-4-6"
	}
	return &AnthropicProvider{apiKey: apiKey, model: model}
}

// NewAnthropicCompatibleProvider creates an Anthropic Messages API client for a custom base URL.
func NewAnthropicCompatibleProvider(id, apiKey, baseURL, presetType string) *AnthropicProvider {
	model := os.Getenv("ANTHROPIC_MODEL")
	if model == "" {
		model = "claude-sonnet-4-6"
	}
	if presetType == "" {
		presetType = WireAnthropicCompat
	}
	return &AnthropicProvider{
		id:         id,
		apiKey:     apiKey,
		model:      model,
		baseURL:    baseURL,
		presetType: presetType,
	}
}

func anthropicMessagesURL(baseURL string) string {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return "https://api.anthropic.com/v1/messages"
	}
	if strings.HasSuffix(baseURL, "/v1/messages") {
		return baseURL
	}
	if strings.HasSuffix(baseURL, "/v1") {
		return baseURL + "/messages"
	}
	return baseURL + "/v1/messages"
}

func anthropicModelsURL(baseURL string) string {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return "https://api.anthropic.com/v1/models"
	}
	if strings.HasSuffix(baseURL, "/v1/models") {
		return baseURL
	}
	if strings.HasSuffix(baseURL, "/v1") {
		return baseURL + "/models"
	}
	return baseURL + "/v1/models"
}

func (p *AnthropicProvider) ID() string {
	if p.id != "" {
		return p.id
	}
	return "anthropic"
}

func (p *AnthropicProvider) usesDynamicModels() bool {
	return IsCustomProviderID(p.id)
}

func (p *AnthropicProvider) staticModels() []ModelInfo {
	providerID := p.ID()
	all := make([]ModelInfo, 0, len(AnthropicModels))
	for _, m := range AnthropicModels {
		all = append(all, ModelInfo{
			ID:                  m.ID,
			Name:                m.Name,
			ProviderID:          providerID,
			ActiveByDefault:     m.ActiveByDefault,
			Default:             m.ID == p.model,
			InputPricePerM:      m.InputPricePerM,
			OutputPricePerM:     m.OutputPricePerM,
			SupportsImages:      m.SupportsImages,
			ContextWindowTokens: defaultContextWindowTokens(m.ID, m.ContextWindowTokens),
		})
	}
	return all
}

type anthropicModelsResponse struct {
	Data []struct {
		ID          string `json:"id"`
		DisplayName string `json:"display_name"`
	} `json:"data"`
}

func (p *AnthropicProvider) fetchDynamicModels(ctx context.Context) []ModelInfo {
	if strings.TrimSpace(p.baseURL) == "" {
		return nil
	}
	url := anthropicModelsURL(p.baseURL)

	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		slog.Warn("failed to create anthropic models request", "provider", p.ID(), "err", err)
		return nil
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("anthropic-version", "2023-06-01")
	if p.apiKey != "" {
		req.Header.Set("x-api-key", p.apiKey)
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		slog.Warn("failed to fetch anthropic models", "provider", p.ID(), "url", url, "err", err)
		return nil
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		slog.Warn("anthropic models endpoint returned non-200", "provider", p.ID(), "status", resp.StatusCode, "body", string(body))
		return nil
	}

	var listResp anthropicModelsResponse
	if err := json.NewDecoder(resp.Body).Decode(&listResp); err != nil {
		slog.Warn("failed to decode anthropic models response", "provider", p.ID(), "err", err)
		return nil
	}

	providerID := p.ID()
	var models []ModelInfo
	for _, m := range listResp.Data {
		name := m.DisplayName
		if name == "" {
			name = m.ID
		}
		models = append(models, ModelInfo{
			ID:              m.ID,
			Name:            name,
			ProviderID:      providerID,
			ActiveByDefault: true,
			SupportsImages:  modelNameSuggestsVision(m.ID),
		})
	}
	slog.Debug("fetched anthropic models", "provider", providerID, "count", len(models))
	if models == nil {
		models = []ModelInfo{}
	}
	return models
}

// RefreshModels clears cached model list for compatible endpoints.
func (p *AnthropicProvider) RefreshModels() {
	p.modelsMu.Lock()
	p.cachedModels = nil
	p.modelsOnce = sync.Once{}
	p.modelsMu.Unlock()
}

func (p *AnthropicProvider) Models() []ModelInfo {
	if !p.usesDynamicModels() {
		return p.staticModels()
	}

	p.modelsOnce.Do(func() {
		fetched := p.fetchDynamicModels(context.Background())
		p.modelsMu.Lock()
		if len(fetched) > 0 {
			p.cachedModels = fetched
		} else {
			// Compatible endpoints: do not inject the built-in Claude catalog on fetch failure.
			p.cachedModels = []ModelInfo{}
		}
		p.modelsMu.Unlock()
	})
	p.modelsMu.Lock()
	list := p.cachedModels
	p.modelsMu.Unlock()
	return list
}

func (p *AnthropicProvider) StreamChat(ctx context.Context, req StreamRequest) (<-chan StreamEvent, error) {
	model := req.Model
	if model == "" {
		model = p.model
	}

	messages := make([]anthropicMessage, 0, len(req.Messages))
	for i := 0; i < len(req.Messages); i++ {
		m := req.Messages[i]
		if m.Role == "system" {
			continue
		}

		if m.ToolCallID != "" {
			// Tool result: collect consecutive tool results into one user message
			// (Anthropic requires alternating roles, so all results for one turn go together)
			var blocks []map[string]any
			for i < len(req.Messages) && req.Messages[i].ToolCallID != "" {
				tr := req.Messages[i]
				var output string
				if err := json.Unmarshal(tr.Content, &output); err != nil {
					output = string(tr.Content)
				}
				// When the tool result carries images, the content becomes an
				// array of blocks: the text output followed by image blocks.
				// Anthropic supports image blocks directly inside tool_result.
				if len(tr.Images) > 0 {
					content := []map[string]any{{"type": "text", "text": output}}
					for _, img := range tr.Images {
						content = append(content, map[string]any{
							"type": "image",
							"source": map[string]any{
								"type":       "base64",
								"media_type": img.MediaType,
								"data":       img.Data,
							},
						})
					}
					blocks = append(blocks, map[string]any{
						"type":        "tool_result",
						"tool_use_id": tr.ToolCallID,
						"content":     content,
					})
				} else {
					blocks = append(blocks, map[string]any{
						"type":        "tool_result",
						"tool_use_id": tr.ToolCallID,
						"content":     output,
					})
				}
				i++
			}
			i-- // outer loop will increment
			messages = append(messages, anthropicMessage{Role: "user", Content: blocks})
		} else if m.ToolCalls != nil {
			// Assistant message with tool calls: convert from OpenAI format to Anthropic tool_use blocks
			type oaiFn struct {
				Name      string `json:"name"`
				Arguments string `json:"arguments"`
			}
			type oaiCall struct {
				ID       string `json:"id"`
				Function oaiFn  `json:"function"`
			}
			var calls []oaiCall
			var blocks []map[string]any
			if err := json.Unmarshal(m.ToolCalls, &calls); err == nil {
				if m.Content != nil {
					var text string
					if err := json.Unmarshal(m.Content, &text); err == nil && text != "" {
						blocks = append(blocks, map[string]any{"type": "text", "text": text})
					}
				}
				for _, call := range calls {
					var input any
					if err := json.Unmarshal([]byte(call.Function.Arguments), &input); err != nil {
						input = map[string]any{}
					}
					blocks = append(blocks, map[string]any{
						"type":  "tool_use",
						"id":    call.ID,
						"name":  call.Function.Name,
						"input": input,
					})
				}
			}
			messages = append(messages, anthropicMessage{Role: "assistant", Content: blocks})
		} else if len(m.Images) > 0 {
			// Plain message with image attachments (e.g. a capability probe or a
			// user-supplied image): build a content array of text + image blocks.
			var text string
			json.Unmarshal(m.Content, &text)
			blocks := []map[string]any{}
			if text != "" {
				blocks = append(blocks, map[string]any{"type": "text", "text": text})
			}
			for _, img := range m.Images {
				blocks = append(blocks, map[string]any{
					"type": "image",
					"source": map[string]any{
						"type":       "base64",
						"media_type": img.MediaType,
						"data":       img.Data,
					},
				})
			}
			messages = append(messages, anthropicMessage{Role: m.Role, Content: blocks})
		} else {
			var content any
			if err := json.Unmarshal(m.Content, &content); err != nil {
				content = string(m.Content)
			}
			messages = append(messages, anthropicMessage{
				Role:    m.Role,
				Content: content,
			})
		}
	}

	// Build system blocks: stable base (cached). L1 SessionSummary is injected into
	// the first user message by the agent loop — not emitted as a system block.
	var systemBlocks any
	cacheEnabled := req.CacheControl != nil && req.CacheControl.Enabled
	if req.BaseSystem != "" || req.SessionSummary != "" || len(req.System) > 0 {
		var blocks []anthropicSystemBlock
		if req.BaseSystem != "" {
			block := anthropicSystemBlock{Type: "text", Text: req.BaseSystem}
			if cacheEnabled {
				block.CacheControl = &anthropicCacheControl{Type: "ephemeral"}
			}
			blocks = append(blocks, block)
		} else if len(req.System) > 0 {
			block := anthropicSystemBlock{Type: "text", Text: strings.Join(req.System, "\n\n")}
			if cacheEnabled {
				block.CacheControl = &anthropicCacheControl{Type: "ephemeral"}
			}
			blocks = append(blocks, block)
		}
		// Legacy fallback: if SessionSummary is still set, append without cache_control.
		if req.SessionSummary != "" {
			blocks = append(blocks, anthropicSystemBlock{Type: "text", Text: req.SessionSummary})
		}
		systemBlocks = blocks
	} else {
		systemBlocks = ""
	}

	// Prefix-accumulation: mark last content block of last message.
	if cacheEnabled && req.CacheControl != nil && req.CacheControl.BreakpointMessages && len(messages) > 0 {
		last := &messages[len(messages)-1]
		switch c := last.Content.(type) {
		case []map[string]any:
			if len(c) > 0 {
				c[len(c)-1]["cache_control"] = map[string]string{"type": "ephemeral"}
				last.Content = c
			}
		case string:
			last.Content = []map[string]any{{
				"type":          "text",
				"text":          c,
				"cache_control": map[string]string{"type": "ephemeral"},
			}}
		}
	}

	tools := make([]anthropicTool, 0, len(req.Tools))
	for i, t := range req.Tools {
		toolDef := anthropicTool{
			Name:        t.Name,
			Description: t.Description,
			InputSchema: t.Parameters,
		}
		if cacheEnabled && i == len(req.Tools)-1 {
			toolDef.CacheControl = &anthropicCacheControl{Type: "ephemeral"}
		}
		tools = append(tools, toolDef)
	}

	maxOut := req.MaxTokens
	if maxOut <= 0 {
		maxOut = 4096
	}
	body := anthropicRequest{
		Model:       model,
		MaxTokens:   maxOut,
		System:      systemBlocks, // ✅ P1修改: 使用blocks或string
		Messages:    messages,
		Tools:       tools,
		Stream:      true,
		Temperature: req.Temperature,
	}
	if req.ReasoningMode != "" {
		applyAnthropicReasoning(&body, p.presetType, req.ReasoningMode)
	}

	ApplyBuiltinSamplingToRequest(&req)
	body.Temperature = req.Temperature

	jsonBody, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}
	jsonBody, err = MergeRequestBody(jsonBody, req.RequestParams)
	if err != nil {
		return nil, fmt.Errorf("merge request params: %w", err)
	}

	slog.Debug("anthropic stream request",
		"model", model,
		"body_bytes", len(jsonBody),
		"kv_cache", DescribeKVCacheStatus(req, p.presetType, p.id),
	)

	httpReq, err := http.NewRequestWithContext(ctx, "POST", anthropicMessagesURL(p.baseURL), bytes.NewReader(jsonBody))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-api-key", p.apiKey)
	httpReq.Header.Set("anthropic-version", "2023-06-01")

	client := &http.Client{Timeout: 600 * time.Second}
	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("send request: %w", err)
	}
	slog.Debug("anthropic stream connected", "model", model, "status", resp.StatusCode)

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return nil, fmt.Errorf("anthropic API error %d: %s", resp.StatusCode, string(body))
	}

	ch := make(chan StreamEvent, 256)
	go p.streamEvents(resp.Body, ch)
	return ch, nil
}

func (p *AnthropicProvider) streamEvents(body io.ReadCloser, ch chan<- StreamEvent) {
	defer body.Close()
	defer close(ch)

	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	var currentToolID string
	var currentToolName string
	usage := TokenUsage{}
	usageDirty := false
	finishSent := false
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

		var evt anthropicEvent
		if err := json.Unmarshal([]byte(data), &evt); err != nil {
			continue
		}

		switch evt.Type {
		case "message_start":
			if evt.Message != nil && evt.Message.Usage != nil {
				usage.InputTokens = evt.Message.Usage.InputTokens
				usage.OutputTokens = evt.Message.Usage.OutputTokens
				usage.CacheReadTokens = evt.Message.Usage.CacheReadInputTokens
				usage.CacheWriteTokens = evt.Message.Usage.CacheCreationInputTokens
				usageDirty = true
			}
		case "content_block_start":
			if evt.ContentBlock != nil && evt.ContentBlock.Type == "tool_use" {
				currentToolID = evt.ContentBlock.ID
				currentToolName = evt.ContentBlock.Name
				// Don't send the placeholder `{}` from content_block_start as ToolInput.
				// Anthropic always sends `"input":{}` here; the real input arrives
				// exclusively via input_json_delta events. Sending `{}` would prepend
				// it to the accumulated delta bytes, producing invalid JSON.
				ch <- StreamEvent{
					Type:       EventToolCallStart,
					ToolCallID: currentToolID,
					ToolName:   currentToolName,
				}
			}
		case "content_block_delta":
			if evt.Delta != nil {
				switch evt.Delta.Type {
				case "text_delta":
					ch <- StreamEvent{Type: EventTextDelta, Text: evt.Delta.Text}
				case "input_json_delta":
					if currentToolID != "" {
						ch <- StreamEvent{
							Type:       EventToolCallDelta,
							ToolCallID: currentToolID,
							ToolName:   currentToolName,
							ToolInput:  []byte(evt.Delta.PartialJson),
						}
					}
				case "thinking_delta":
					ch <- StreamEvent{Type: EventReasoning, Text: evt.Delta.Thinking}
				}
			}
		case "content_block_stop":
			if currentToolID != "" {
				ch <- StreamEvent{Type: EventToolCallEnd, ToolCallID: currentToolID, ToolName: currentToolName}
				currentToolID = ""
				currentToolName = ""
			}
		case "message_stop":
			// Emit usage here; finish was already emitted by message_delta.
			if usageDirty {
				u := usage
				ch <- StreamEvent{Type: EventUsage, Usage: &u}
				usageDirty = false
			}
		case "message_delta":
			if evt.Usage != nil {
				// message_delta carries the final OutputTokens count.
				if evt.Usage.OutputTokens > 0 {
					usage.OutputTokens = evt.Usage.OutputTokens
					usageDirty = true
				}
			}
			if evt.Delta != nil && evt.Delta.StopReason != "" {
				// Normalise "max_tokens" → "length" for cross-provider consistency.
				reason := evt.Delta.StopReason
				if reason == "max_tokens" {
					reason = "length"
				}
				emitFinish(reason)
			}
		case "error":
			ch <- StreamEvent{Type: EventError, Error: evt.Error}
		}
	}

	if err := scanner.Err(); err != nil {
		ch <- StreamEvent{Type: EventError, Error: fmt.Sprintf("stream read error: %v", err)}
		return
	}
	if !finishSent {
		emitFinish("stop")
	}
}

// Anthropic API types

type anthropicRequest struct {
	Model       string             `json:"model"`
	MaxTokens   int                `json:"max_tokens"`
	System      any                `json:"system,omitempty"` // ✅ P1修改: 支持string或[]anthropicSystemBlock
	Messages    []anthropicMessage `json:"messages"`
	Tools       []anthropicTool    `json:"tools,omitempty"`
	Stream      bool               `json:"stream"`
	Temperature float64            `json:"temperature,omitempty"`
	Thinking    any                `json:"thinking,omitempty"`
}

// anthropicSystemBlock P1新增: Anthropic system block with cache_control
type anthropicSystemBlock struct {
	Type         string                 `json:"type"` // "text"
	Text         string                 `json:"text"`
	CacheControl *anthropicCacheControl `json:"cache_control,omitempty"`
}

// anthropicCacheControl P1新增: Anthropic cache_control标记
type anthropicCacheControl struct {
	Type string `json:"type"` // "ephemeral"
}

type anthropicMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type anthropicTool struct {
	Name         string                 `json:"name"`
	Description  string                 `json:"description"`
	InputSchema  json.RawMessage        `json:"input_schema"`
	CacheControl *anthropicCacheControl `json:"cache_control,omitempty"`
}

type anthropicEvent struct {
	Type         string                 `json:"type"`
	Index        int                    `json:"index,omitempty"`
	Message      *anthropicMessageInfo  `json:"message,omitempty"`
	ContentBlock *anthropicContentBlock `json:"content_block,omitempty"`
	Delta        *anthropicDelta        `json:"delta,omitempty"`
	Usage        *anthropicUsage        `json:"usage,omitempty"`
	Error        string                 `json:"error,omitempty"`
}

type anthropicMessageInfo struct {
	Usage *anthropicUsage `json:"usage,omitempty"`
}

type anthropicUsage struct {
	InputTokens              int `json:"input_tokens,omitempty"`
	OutputTokens             int `json:"output_tokens,omitempty"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens,omitempty"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens,omitempty"`
}

type anthropicContentBlock struct {
	Type  string          `json:"type"`
	ID    string          `json:"id,omitempty"`
	Name  string          `json:"name,omitempty"`
	Input json.RawMessage `json:"input,omitempty"`
	Text  string          `json:"text,omitempty"`
}

type anthropicDelta struct {
	Type         string `json:"type"`
	Text         string `json:"text,omitempty"`
	PartialJson  string `json:"partial_json,omitempty"`
	Thinking     string `json:"thinking,omitempty"`
	StopReason   string `json:"stop_reason,omitempty"`
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}