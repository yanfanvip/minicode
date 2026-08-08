package provider

// ReasoningUI describes which selector control the frontend should show.
type ReasoningUI string

const (
	ReasoningUIToggle ReasoningUI = "toggle"
	ReasoningUIEffort ReasoningUI = "effort"
)

// ReasoningUIFor returns the UI mode for a stored provider_type.
// Toggle = on/off only; Effort = none/low/medium/high.
func ReasoningUIFor(providerType string) ReasoningUI {
	switch providerType {
	case "qwen", "bailian", "minimax", "mimo":
		return ReasoningUIToggle
	case "anthropic", WireAnthropicCompat:
		return ReasoningUIToggle
	case "deepseek":
		return ReasoningUIEffort
	case "volcengine":
		return ReasoningUIEffort
	case "qianfan":
		return ReasoningUIEffort
	case "zhipu":
		return ReasoningUIEffort
	case "stepfun":
		return ReasoningUIEffort
	case "tencent":
		return ReasoningUIEffort
	case "huawei":
		return ReasoningUIEffort
	case "sensenova":
		return ReasoningUIEffort
	case "iflytek":
		return ReasoningUIEffort
	case "ctyun":
		return ReasoningUIEffort
	case "chinamobile":
		return ReasoningUIEffort
	case "unicom":
		return ReasoningUIEffort
	case "datacanvas":
		return ReasoningUIEffort
	case "ollama":
		return ReasoningUIEffort
	case WireOpenAICompat:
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
// Each vendor uses different JSON fields (enable_thinking, thinking.type, reasoning_effort, …).
//
// ┌──────────────────┬──────────────────────────────────┬──────────────────────────────┐
// │ 类型             │ 关闭字段                         │ 开启字段                      │
// ├──────────────────┼──────────────────────────────────┼──────────────────────────────┤
// │ bailian/qwen     │ enable_thinking: false           │ enable_thinking: true        │
// │ deepseek         │ thinking.type:"disabled"         │ thinking.type:"enabled"      │
// │                  │                                  │ + reasoning_effort           │
// │ volcengine       │ thinking.type:"disabled"         │ thinking.type:"enabled"      │
// │                  │                                  │ + reasoning_effort           │
// │ minimax          │ thinking.type:"disabled"         │ thinking.type:"adaptive"     │
// │ mimo             │ thinking.type:"disabled"         │ thinking.type:"enabled"      │
// │                  │                                  │ + budget_tokens              │
// │ ollama           │ reasoning_effort:"none"          │ reasoning_effort: level      │
// │ tencent          │ reasoning_effort:"none"          │ reasoning_effort: level      │
// │ huawei           │ reasoning_effort:"none"          │ reasoning_effort: level      │
// │ qianfan          │ reasoning_effort:"none"          │ reasoning_effort: level      │
// │ zhipu            │ reasoning_effort:"none"          │ reasoning_effort: level      │
// │ stepfun          │ reasoning_effort:"none"          │ reasoning_effort: level      │
// │ sensenova        │ reasoning_effort:"none"          │ reasoning_effort: level      │
// │ iflytek          │ reasoning_effort:"none"          │ reasoning_effort: level      │
// │ ctyun            │ reasoning_effort:"none"          │ reasoning_effort: level      │
// │ chinamobile      │ reasoning_effort:"none"          │ reasoning_effort: level      │
// │ unicom           │ reasoning_effort:"none"          │ reasoning_effort: level      │
// │ datacanvas       │ reasoning_effort:"none"          │ reasoning_effort: level      │
// │ openai_compat    │ reasoning.effort: mode           │ reasoning.effort: mode       │
// │ anthropic        │ thinking.type:"disabled"         │ thinking.type:"enabled"      │
// │                  │                                  │ + budget_tokens              │
// └──────────────────┴──────────────────────────────────┴──────────────────────────────┘
var openAIReasoningTemplates = map[string]openAIReasoningFn{
	// DashScope 系（百炼 / 通义千问）：enable_thinking boolean
	"qwen":    applyDashscopeThinking,
	"bailian": applyDashscopeThinking,
	// DeepSeek：thinking.type + reasoning_effort
	"deepseek": applyDeepSeekThinking,
	// 字节方舟（代理豆包）：thinking.type + reasoning_effort（同 DeepSeek 格式）
	"volcengine": applyDeepSeekThinking,
	// MiniMax：thinking.type adaptive / disabled
	"minimax": applyMiniMaxThinking,
	// MiMo：thinking.type enabled / disabled + budget_tokens（无 effort 粒度）
	"mimo": applyMiMoThinking,
	// Ollama：reasoning_effort string
	"ollama": applyOllamaReasoningEffort,
	// 腾讯混元：reasoning_effort
	"tencent": applyOllamaReasoningEffort,
	// 华为云：reasoning_effort
	"huawei": applyOllamaReasoningEffort,
	// 百度千帆：reasoning_effort
	"qianfan": applyOllamaReasoningEffort,
	// 智谱：reasoning_effort
	"zhipu": applyOllamaReasoningEffort,
	// 阶跃星辰：reasoning_effort
	"stepfun": applyOllamaReasoningEffort,
	// 商汤 SenseNova：reasoning_effort
	"sensenova": applyOllamaReasoningEffort,
	// 讯飞星辰：reasoning_effort
	"iflytek": applyOllamaReasoningEffort,
	// 天翼云：reasoning_effort
	"ctyun": applyOllamaReasoningEffort,
	// 中国移动：reasoning_effort
	"chinamobile": applyOllamaReasoningEffort,
	// 中国联通：reasoning_effort
	"unicom": applyOllamaReasoningEffort,
	// 九章云极：reasoning_effort
	"datacanvas": applyOllamaReasoningEffort,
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

// 自定义 OpenAI 兼容：reasoning.effort（关闭时也发送 "none" 以显式禁用）
func applyOpenAICompatReasoning(body *oaiRequest, mode string) {
	if mode == "" || mode == "none" {
		body.Reasoning = &oaiReasoningEffort{Effort: "none"}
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
