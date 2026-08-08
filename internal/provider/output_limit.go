package provider

const (
	// DefaultMaxOutputTokens is the per-step completion budget for the main agent loop.
	DefaultMaxOutputTokens = 8192
	// ReasoningMaxOutputTokens is used when thinking/reasoning mode is enabled.
	// Total budget including both thinking and output tokens.
	ReasoningMaxOutputTokens = 16384
	// ReasoningBudgetTokens is the maximum tokens allocated for thinking/reasoning content.
	// This is used for providers that support separating thinking and output budgets (e.g., Anthropic).
	// Set to half of ReasoningMaxOutputTokens so the model has room for output after thinking.
	ReasoningBudgetTokens = 8192
)

// ResolveMaxOutputTokens returns the completion token budget for a request.
func ResolveMaxOutputTokens(reasoningMode string) int {
	if reasoningMode != "" && reasoningMode != "none" {
		return ReasoningMaxOutputTokens
	}
	return DefaultMaxOutputTokens
}

// ResolveMaxOutputTokensForAgent applies per-agent output budgets.
func ResolveMaxOutputTokensForAgent(agentName, reasoningMode string) int {
	if reasoningMode == "" || reasoningMode == "none" {
		switch agentName {
		case "plan", "breakdown", "chat", "note", "index":
			return 4096
		}
		return DefaultMaxOutputTokens
	}
	base := ResolveMaxOutputTokens(reasoningMode)
	switch agentName {
	case "plan", "breakdown":
		if base > 12288 {
			return 12288
		}
	case "chat", "note":
		if base > 8192 {
			return 8192
		}
	}
	return base
}

type openAIOutputLimitFn func(body *oaiRequest, tokens int)

// openAIOutputLimitTemplates maps provider_type to its output-token JSON field.
// Vendors differ: some use max_tokens, others max_completion_tokens.
var openAIOutputLimitTemplates = map[string]openAIOutputLimitFn{
	"mimo": applyOpenAIMaxCompletionTokens,
}

// applyOpenAIOutputLimit sets the provider-specific output token limit on a chat request.
func applyOpenAIOutputLimit(body *oaiRequest, presetType, wireType string, tokens int) {
	if tokens <= 0 {
		return
	}
	if fn, ok := openAIOutputLimitTemplates[presetType]; ok {
		fn(body, tokens)
		return
	}
	_ = wireType
	applyOpenAIMaxTokens(body, tokens)
}

func applyOpenAIMaxTokens(body *oaiRequest, tokens int) {
	body.MaxCompletionTokens = 0
	body.MaxTokens = tokens
}

func applyOpenAIMaxCompletionTokens(body *oaiRequest, tokens int) {
	body.MaxTokens = 0
	body.MaxCompletionTokens = tokens
}
