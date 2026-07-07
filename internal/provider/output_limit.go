package provider

const (
	// DefaultMaxOutputTokens is the per-step completion budget for the main agent loop.
	DefaultMaxOutputTokens = 8192
	// ReasoningMaxOutputTokens is used when thinking/reasoning mode is enabled.
	// Total budget including both thinking and output tokens.
	ReasoningMaxOutputTokens = 32768
	// ReasoningBudgetTokens is the maximum tokens allocated for thinking/reasoning content.
	// This is used for providers that support separating thinking and output budgets (e.g., Anthropic).
	// Set to half of ReasoningMaxOutputTokens so the model has room for output after thinking.
	ReasoningBudgetTokens = 16384
)

// ResolveMaxOutputTokens returns the completion token budget for a request.
func ResolveMaxOutputTokens(reasoningMode string) int {
	if reasoningMode != "" && reasoningMode != "off" {
		return ReasoningMaxOutputTokens
	}
	return DefaultMaxOutputTokens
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
