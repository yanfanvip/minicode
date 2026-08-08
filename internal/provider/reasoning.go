package provider

// ReasoningUI describes which selector control the frontend should show.
type ReasoningUI string

const (
	ReasoningUIToggle ReasoningUI = "toggle"
	ReasoningUIEffort ReasoningUI = "effort"
)

// ReasoningUIFor returns the UI mode for a stored provider_type.
func ReasoningUIFor(providerType string) ReasoningUI {
	switch providerType {
	case "qwen", "bailian", "minimax", "mimo", "anthropic", WireAnthropicCompat:
		return ReasoningUIToggle
	case "deepseek", "volcengine", "qianfan", "zhipu", "ollama", WireOpenAICompat:
		return ReasoningUIEffort
	default:
		if WireTypeFor(providerType) == WireAnthropicCompat {
			return ReasoningUIToggle
		}
		return ReasoningUIEffort
	}
}

type oaiReasoningEffort struct {
	Effort string `json:"effort,omitempty"`
}

type oaiThinkingType struct {
	Type         string `json:"type"`
	BudgetTokens *int   `json:"budget_tokens,omitempty"`
}

// openAIReasoningFn applies provider-specific thinking/reasoning fields to a chat request.
type openAIReasoningFn func(body *oaiRequest, mode string)

// openAIReasoningTemplates maps provider_type to its request-body template.
// Each vendor uses different JSON fields (enable_thinking, thinking.type, reasoning.effort, …).
var openAIReasoningTemplates = map[string]openAIReasoningFn{
	"qwen":     applyDashscopeThinking,
	"bailian":  applyDashscopeThinking,
	"deepseek": applyDeepSeekThinking,
	"minimax":  applyMiniMaxThinking,
	"mimo":     applyMiMoThinking,
	"ollama":   applyOllamaReasoningEffort,
}

// applyOpenAIReasoning mutates an OpenAI-compatible request body for thinking mode.
func applyOpenAIReasoning(body *oaiRequest, presetType, wireType, mode string) {
	clearOpenAIReasoningFields(body)
	if fn, ok := openAIReasoningTemplates[presetType]; ok {
		fn(body, mode)
		return
	}
	if wireType == WireOllama {
		applyOllamaReasoningEffort(body, mode)
		return
	}
	if wireType == WireOpenAICompat {
		applyOpenAICompatReasoning(body, mode)
	}
}

func clearOpenAIReasoningFields(body *oaiRequest) {
	body.Reasoning = nil
	body.ReasoningEffort = nil
	body.EnableThinking = nil
	body.Thinking = nil
}

// 百炼 / 通义：enable_thinking boolean
func applyDashscopeThinking(body *oaiRequest, mode string) {
	v := mode != "" && mode != "none"
	body.EnableThinking = &v
}

// DeepSeek：thinking.type + reasoning_effort
func applyDeepSeekThinking(body *oaiRequest, mode string) {
	if mode == "" || mode == "none" {
		body.Thinking = &oaiThinkingType{Type: "disabled"}
		return
	}
	effort := mode
	if effort == "medium" {
		effort = "high"
	}
	body.Thinking = &oaiThinkingType{Type: "enabled"}
	body.ReasoningEffort = strPtr(effort)
}

// MiniMax：thinking.type adaptive / disabled
func applyMiniMaxThinking(body *oaiRequest, mode string) {
	if mode == "" || mode == "none" {
		body.Thinking = &oaiThinkingType{Type: "disabled"}
		return
	}
	body.Thinking = &oaiThinkingType{Type: "adaptive"}
}

// MiMo Chat Completions：thinking.type enabled / disabled（无 effort 粒度）
func applyMiMoThinking(body *oaiRequest, mode string) {
	if mode == "" || mode == "none" {
		body.Thinking = &oaiThinkingType{Type: "disabled"}
		return
	}
	budgetTokens := ReasoningBudgetTokens
	body.Thinking = &oaiThinkingType{Type: "enabled", BudgetTokens: &budgetTokens}
}

// Ollama：reasoning_effort
func applyOllamaReasoningEffort(body *oaiRequest, mode string) {
	if mode == "" || mode == "none" {
		body.ReasoningEffort = strPtr("none")
		return
	}
	body.ReasoningEffort = strPtr(mode)
}

// 自定义 OpenAI 兼容：reasoning.effort
func applyOpenAICompatReasoning(body *oaiRequest, mode string) {
	if mode == "" || mode == "none" {
		return
	}
	body.Reasoning = &oaiReasoningEffort{Effort: mode}
}

func applyAnthropicReasoning(body *anthropicRequest, presetType, mode string) {
	if mode == "" || mode == "none" {
		body.Thinking = map[string]string{"type": "disabled"}
		return
	}
	_ = presetType
	body.Thinking = map[string]any{
		"type":          "enabled",
		"budget_tokens": ReasoningBudgetTokens,
	}
}

func strPtr(s string) *string { return &s }
