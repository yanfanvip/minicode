package provider

// 思考档位全局统一 token 预算表：所有模型、所有子代理严格按档位取值。
//
//	档位          budget_tokens   max_completion_tokens
//	关 (none)    0               6144
//	低 (low)     4096            8192
//	中 (medium)  8192            16384
//	高 (high)    16384           32768
//
// max_completion_tokens 是思考+正文总预算（budget 为其中的思考部分）。
const (
	// 思考预算（thinking budget_tokens）分档，关档为 0（不下发 budget 字段）。
	// 低档 4096：过小（如 2048）会把思考掐断，未完成的推理随正文续写输出，
	// 造成「思考混进正文」。
	ReasoningBudgetLow    = 4096
	ReasoningBudgetMedium = 8192
	ReasoningBudgetHigh   = 16384

	// 输出总预算（max_completion_tokens，思考+正文）分档。
	MaxOutputTokensNone   = 6144
	MaxOutputTokensLow    = 8192
	MaxOutputTokensMedium = 16384
	MaxOutputTokensHigh   = 32768
)

// normalizeReasoningMode 归一化思考档位为 none/low/medium/high。
// 空串与 "none" 视为关闭；未知的开启档位按 medium 处理
// （与历史 ReasoningMaxOutputTokens/ReasoningBudgetTokens 数值一致）。
func normalizeReasoningMode(mode string) string {
	switch mode {
	case "":
		return "none"
	case "none", "low", "medium", "high":
		return mode
	default:
		return "medium"
	}
}

// ReasoningBudgetTokensFor 返回档位的 thinking budget_tokens（关档为 0）。
func ReasoningBudgetTokensFor(mode string) int {
	switch normalizeReasoningMode(mode) {
	case "low":
		return ReasoningBudgetLow
	case "medium":
		return ReasoningBudgetMedium
	case "high":
		return ReasoningBudgetHigh
	}
	return 0
}

// ResolveMaxOutputTokens returns the completion token budget for a request
// （max_completion_tokens，思考+正文总预算），按思考档位全局统一取值。
func ResolveMaxOutputTokens(mode string) int {
	switch normalizeReasoningMode(mode) {
	case "low":
		return MaxOutputTokensLow
	case "medium":
		return MaxOutputTokensMedium
	case "high":
		return MaxOutputTokensHigh
	}
	return MaxOutputTokensNone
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
