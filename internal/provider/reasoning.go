package provider

import (
	"encoding/json"
	"net/http"
	"strings"
)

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
	case "qwen", "bailian", "minimax":
		return ReasoningUIToggle
	case "mimo":
		// MiMo v2.6 起支持 budget_tokens 分档（低/中/高），不再是纯开关
		return ReasoningUIEffort
	case "llamacpp":
		// llama.cpp：reasoning_effort 分档（none/low/medium/high）
		return ReasoningUIEffort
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
	case "moonshot", "baichuan", "agnes", "longcat":
		return ReasoningUIEffort
	case "modelbest", "antling", "ai360", "scnet":
		return ReasoningUIEffort
	case "siliconflow", "groq", "together", "fireworks", "deepinfra", "cerebras":
		return ReasoningUIEffort
	case "ppio", "qiniu":
		return ReasoningUIEffort
	case "gemini", "xai", "mistral", "perplexity", "cohere", "nvidia":
		return ReasoningUIEffort
	case WireOpenAICompat:
		return ReasoningUIEffort
	default:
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
// │                  │                                  │ + budget_tokens(2K/8K/16K)   │
// │ llamacpp         │ reasoning_effort:"none"          │ reasoning_effort: level      │
// │                  │ + chat_template_kwargs           │ + reasoning_budget_tokens    │
// │                  │   .enable_thinking: false        │   (2K/8K/16K)                │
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
// │ longcat/ppio/    │ reasoning_effort:"none"          │ reasoning_effort: level      │
// │ qiniu/gemini/    │                                  │                              │
// │ xai/mistral/     │                                  │                              │
// │ perplexity/      │                                  │                              │
// │ cohere/nvidia/   │                                  │                              │
// │ moonshot/baichuan│                                  │                              │
// │ agnes/siliconflow│                                  │                              │
// │ together/fireworks│                                 │                              │
// │ cerebras 等      │                                  │                              │
// │ groq/deepinfra   │ reasoning_effort:"none"          │ reasoning_effort: level      │
// │                  │ + reasoning_format:"parsed"      │ + reasoning_format:"parsed"  │
// │ openai_compat    │ reasoning.effort: mode           │ reasoning.effort: mode       │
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
	// MiMo：thinking.type enabled / disabled + budget_tokens（低/中/高 = 2K/8K/16K 分档）
	"mimo": applyMiMoThinking,
	// llama.cpp（llama-server）：reasoning_effort + reasoning_budget_tokens 分档
	"llamacpp": applyLlamaCppThinking,
	// 腾讯混元：reasoning_effort
	"tencent": applyReasoningEffortField,
	// 华为云：reasoning_effort
	"huawei": applyReasoningEffortField,
	// 百度千帆：reasoning_effort
	"qianfan": applyReasoningEffortField,
	// 智谱：reasoning_effort
	"zhipu": applyReasoningEffortField,
	// 阶跃星辰：reasoning_effort
	"stepfun": applyReasoningEffortField,
	// 商汤 SenseNova：reasoning_effort
	"sensenova": applyReasoningEffortField,
	// 讯飞星辰：reasoning_effort
	"iflytek": applyReasoningEffortField,
	// 天翼云：reasoning_effort
	"ctyun": applyReasoningEffortField,
	// 中国移动：reasoning_effort
	"chinamobile": applyReasoningEffortField,
	// 中国联通：reasoning_effort
	"unicom": applyReasoningEffortField,
	// 九章云极：reasoning_effort
	"datacanvas": applyReasoningEffortField,
	// 美团 LongCat：reasoning_effort
	"longcat": applyReasoningEffortField,
	// PPIO 派欧云 / 七牛云：reasoning_effort
	"ppio":  applyReasoningEffortField,
	"qiniu": applyReasoningEffortField,
	// 海外原厂 / 推理服务：reasoning_effort
	"gemini":     applyReasoningEffortField,
	"xai":        applyReasoningEffortField,
	"mistral":    applyReasoningEffortField,
	"perplexity": applyReasoningEffortField,
	"cohere":     applyReasoningEffortField,
	"nvidia":     applyReasoningEffortField,
	// 面壁 MiniCPM / 蚂蚁百灵 / 360 智脑 / 国家超算：reasoning_effort
	"modelbest": applyReasoningEffortField,
	"antling":   applyReasoningEffortField,
	"ai360":     applyReasoningEffortField,
	"scnet":     applyReasoningEffortField,
	// 月之暗面 Kimi / 百川 / Agnes AI / 硅基流动 / 聚合推理服务：
	// reasoning_effort 扁平字段（OpenAI 标准档位；不识别的端点由 4xx 降级链兜底）
	"moonshot":    applyReasoningEffortField,
	"baichuan":    applyReasoningEffortField,
	"agnes":       applyReasoningEffortField,
	"siliconflow": applyReasoningEffortField,
	"together":    applyReasoningEffortField,
	"fireworks":   applyReasoningEffortField,
	"cerebras":    applyReasoningEffortField,
	// Groq / DeepInfra：reasoning_effort 档位 + reasoning_format 强制思考与
	// 正文分字段返回（parsed；raw 会把思考内联进 content）
	"groq":      applyReasoningFormatParsed,
	"deepinfra": applyReasoningFormatParsed,
}

// reasoningHistoryPresets lists preset types whose APIs accept — and in the
// MiMo/DeepSeek/llama.cpp(Qwen3/Qwen4 模板) family require — reasoning_content
// echoed back on assistant history messages (mandatory with tool_calls).
// Everything else stays off: strict endpoints 400 on unknown message fields.
//
// openai_compat 也在名单内：自建/第三方 OpenAI 兼容端点（llama.cpp、
// llamaswap、vLLM、LM Studio 等）多数跑 Qwen3/Qwen4 系 chat 模板，历史 assistant
// 消息缺 reasoning_content 时模板按「无思考」渲染，模型会在下一轮把缺失的推理
// 重写进正文——表现为同一段内容重复输出（用户实测 Qwen4）。名单只按「端点大概
// 能接受该 message 字段」判断；真正的严格端点（OpenAI 官方等）由运行时回撤
// 兜底（OpenAIProvider.reasoningContentSuppressed，见
// matchReasoningContentFieldError）：一旦报错说该字段不识别，就剥掉字段并停止
// 回传重发，不会让请求永久卡死。
var reasoningHistoryPresets = map[string]bool{
	"mimo":           true,
	"deepseek":       true,
	"volcengine":     true,
	"llamacpp":       true,
	WireOpenAICompat: true,
}

// Per-provider tri-state control for echoing thinking content back into the
// request context (mirrors session.ReasoningContext values).
const (
	ReasoningContextAuto = "auto"
	ReasoningContextOn   = "on"
	ReasoningContextOff  = "off"
)

// shouldReplayReasoning reports whether assistant thinking content is echoed
// back into the request context for this provider configuration:
//   - ReasoningContextOff: never
//   - ReasoningContextOn: always (user opted in for a tolerant endpoint)
//   - auto/empty: by endpoint compatibility (reasoningHistoryPresets)
func shouldReplayReasoning(presetType, reasoningContext string) bool {
	switch reasoningContext {
	case ReasoningContextOff:
		return false
	case ReasoningContextOn:
		return true
	default:
		return reasoningHistoryPresets[presetType]
	}
}

// shouldReplayReasoningWithSuppression 在 shouldReplayReasoning 之上叠加运行时
// 回撤：端点已经明确拒绝过 message 级 reasoning_content 之后不再回传（见
// OpenAIProvider.reasoningContentSuppressed）。用户显式选 on 也不绕过该回撤——
// 否则每个请求都要先撞一次错再重发。
func shouldReplayReasoningWithSuppression(presetType, reasoningContext string, suppressed bool) bool {
	if suppressed {
		return false
	}
	return shouldReplayReasoning(presetType, reasoningContext)
}

// reasoningContentFor 返回要写入 oaiMessage.reasoning_content 的值。
// nil = 不发送该字段（端点不认识它）；非 nil = 发送（可为空串）。
//
// 为什么空串也要发：DeepSeek thinking 模式要求历史里的 assistant 消息全部
// 回传 reasoning_content，缺字段直接 400「The `reasoning_content` in the
// thinking mode must be passed back to the API」——模型某一轮没产出思考
// （如思考被禁用/预算耗尽）时该字段缺失也会被判违规，所以白名单内的
// assistant 消息即使没有思考内容也要显式发送空串。
func reasoningContentFor(role, reasoning, presetType, reasoningContext string, suppressed bool) *string {
	if role != "assistant" || !shouldReplayReasoningWithSuppression(presetType, reasoningContext, suppressed) {
		return nil
	}
	return &reasoning
}

// applyOpenAIReasoning mutates an OpenAI-compatible request body for thinking mode.
func applyOpenAIReasoning(body *oaiRequest, presetType, wireType, mode string) {
	clearOpenAIReasoningFields(body)
	if fn, ok := openAIReasoningTemplates[presetType]; ok {
		fn(body, mode)
		return
	}
	if wireType == WireOpenAICompat {
		applyOpenAICompatReasoning(body, mode)
	}
}

func clearOpenAIReasoningFields(body *oaiRequest) {
	body.Reasoning = nil
	body.ReasoningEffort = nil
	body.ReasoningFormat = nil
	body.EnableThinking = nil
	body.Thinking = nil
	body.ChatTemplateKwargs = nil
	body.ReasoningBudgetTokens = nil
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

// MiMo Chat Completions：thinking.type enabled / disabled + budget_tokens 分档。
// budget_tokens 是思考预算上限，低/中/高按全局档位表映射 2048/8192/16384，用于压住思考长度。
func applyMiMoThinking(body *oaiRequest, mode string) {
	if normalizeReasoningMode(mode) == "none" {
		body.Thinking = &oaiThinkingType{Type: "disabled"}
		return
	}
	budget := ReasoningBudgetTokensFor(mode)
	body.Thinking = &oaiThinkingType{Type: "enabled", BudgetTokens: &budget}
}

// applyLlamaCppThinking 控制 llama.cpp（llama-server）的思考分档。
// 请求级字段（tools/server/server-schema.cpp、server-common.cpp，2026-02 master）：
//   - reasoning_effort: "none" 直接关闭思考；其他值透传 chat 模板（模板 caps
//     会校验取值，个别模板非法值报 400，可按模型在界面调档）
//   - reasoning_budget_tokens: 思考 token 预算（0=立即结束思考，N>0=预算上限），
//     仅当模型模板含思考结束标签时生效，按全局档位表取 2K/8K/16K
//   - chat_template_kwargs.enable_thinking: 开/关思考的模板级开关（关闭档双保险）
//
// max_tokens / max_completion_tokens（思考+正文总预算）由 output_limit 层按
// 全局档位表统一设置，本函数不覆盖。
//
// 注意：请求体没有 reasoning_budget 字段（那是服务端启动参数 --reasoning-budget），
// 请求级正确字段名是 reasoning_budget_tokens（别名 thinking_budget_tokens）。
func applyLlamaCppThinking(body *oaiRequest, mode string) {
	if normalizeReasoningMode(mode) == "none" {
		body.ReasoningEffort = strPtr("none")
		body.ChatTemplateKwargs = map[string]any{"enable_thinking": false}
		return
	}
	level := normalizeReasoningMode(mode)
	budget := ReasoningBudgetTokensFor(level)
	body.ReasoningEffort = strPtr(llamaCppEffortFor(level))
	body.ReasoningBudgetTokens = &budget
	body.ChatTemplateKwargs = map[string]any{"enable_thinking": true}
}

// llamaCppEffortFor 把全局三档（low/medium/high）收敛到 llama.cpp chat 模板
// 普遍接受的档位集（low/high）：
//   - Qwen3/Qwen4 系模板的 caps 只认 xhigh/high/low/off，下发 "medium" 会被
//     模板校验拒绝（服务端 400/500，表现为「思考参数非法」）；
//   - 其他思考模板同样至少认 low/high。
//
// 思考长度差异由 reasoning_budget_tokens（2K/8K/16K）与 max_tokens 承担，
// effort 只作为强度提示，因此中档上抬到 high，不发 medium/xhigh。
func llamaCppEffortFor(level string) string {
	switch level {
	case "low":
		return "low"
	default:
		return "high"
	}
}

// 通用 reasoning_effort 字符串字段（腾讯混元/华为云/千帆/智谱等共用）
func applyReasoningEffortField(body *oaiRequest, mode string) {
	if mode == "" || mode == "none" {
		body.ReasoningEffort = strPtr("none")
		return
	}
	body.ReasoningEffort = strPtr(mode)
}

// applyReasoningFormatParsed 适用于支持 reasoning_format 的端点（Groq/DeepInfra）：
// reasoning_effort 档位照发，另发 reasoning_format:"parsed" 强制思考与正文分字段
// 返回（parsed = 思考进独立 reasoning 字段；raw = 思考带标签内联进 content；
// hidden = 丢弃思考）。始终发送该字段——即使当前档位为 none，模型被其他路径
// 触发思考时也保证分字段。不识别该参数的端点由 4xx 降级链兜底。
func applyReasoningFormatParsed(body *oaiRequest, mode string) {
	applyReasoningEffortField(body, mode)
	body.ReasoningFormat = strPtr("parsed")
}

// 自定义 OpenAI 兼容：reasoning.effort（关闭时也发送 "none" 以显式禁用）
func applyOpenAICompatReasoning(body *oaiRequest, mode string) {
	if mode == "" || mode == "none" {
		body.Reasoning = &oaiReasoningEffort{Effort: "none"}
		return
	}
	body.Reasoning = &oaiReasoningEffort{Effort: mode}
}

// applyOpenAIReasoningEffortOnly 仅发送 reasoning_effort 字符串字段——OpenAI
// 官方 Chat Completions API 接受的格式（官方不认 reasoning 对象）。"none" 时
// 不发送任何字段：官方没有显式禁用参数，且部分模型拒绝 "none" 取值。
func applyOpenAIReasoningEffortOnly(body *oaiRequest, mode string) {
	clearOpenAIReasoningFields(body)
	if mode == "" || mode == "none" {
		return
	}
	body.ReasoningEffort = strPtr(mode)
}

// isOfficialOpenAIEndpoint reports whether requests target OpenAI's official
// API, which accepts reasoning_effort but rejects the `reasoning` object used
// by OpenRouter-style gateways.
func isOfficialOpenAIEndpoint(providerID, baseURL string) bool {
	if providerID == "openai" {
		return true
	}
	u := strings.ToLower(strings.TrimSpace(baseURL))
	u = strings.TrimPrefix(u, "https://")
	u = strings.TrimPrefix(u, "http://")
	return u == "api.openai.com" || strings.HasPrefix(u, "api.openai.com/")
}

// reasoningParamNames lists request parameters related to thinking/reasoning,
// most-specific first for the textual fallback matcher.
var reasoningParamNames = []string{"reasoning_format", "reasoning_effort", "enable_thinking", "reasoning", "thinking"}

// matchReasoningParamError reports whether a 4xx response body rejects a
// thinking/reasoning request parameter (unknown parameter or invalid value).
// It returns the normalized parameter name: reasoning, reasoning_effort,
// thinking or enable_thinking.
func matchReasoningParamError(body []byte) (string, bool) {
	var parsed struct {
		Error struct {
			Param string `json:"param"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &parsed) == nil {
		switch {
		case parsed.Error.Param == "reasoning_effort":
			return "reasoning_effort", true
		case parsed.Error.Param == "reasoning_format":
			return "reasoning_format", true
		case parsed.Error.Param == "reasoning_content":
			// message 级字段（不是请求参数）：交给
			// matchReasoningContentFieldError 处理——剥字段，而不是降级档位。
			return "", false
		case strings.HasPrefix(parsed.Error.Param, "reasoning"):
			return "reasoning", true
		case parsed.Error.Param == "thinking", parsed.Error.Param == "enable_thinking":
			return parsed.Error.Param, true
		}
	}
	// Fallback: match by message text when the gateway omits error.param.
	s := string(body)
	if !strings.Contains(s, "reasoning") && !strings.Contains(s, "thinking") {
		return "", false
	}
	if strings.Contains(s, "reasoning_content") {
		// 同一句话里出现 reasoning_content 说明是 message 字段问题。
		return "", false
	}
	lower := strings.ToLower(s)
	if !strings.Contains(lower, "unknown_parameter") && !strings.Contains(lower, "unknown parameter") &&
		!strings.Contains(lower, "invalid_value") && !strings.Contains(lower, "invalid value") &&
		!strings.Contains(lower, "unrecognized request argument") {
		return "", false
	}
	for _, p := range reasoningParamNames {
		if strings.Contains(s, "'"+p+"'") || strings.Contains(s, `"`+p+`"`) ||
			strings.Contains(s, "supplied: "+p) || strings.Contains(s, "supplied:"+p) {
			return p, true
		}
	}
	return "", false
}

// reasoningRejectRelevantStatus reports whether a response status can plausibly
// carry a "your reasoning parameters are wrong" rejection. 400 is the honest
// case; llama.cpp/llamaswap chat-template validation and several gateways
// answer 422/500/502/503 instead. 429 (rate limit), 401/403/404/408 are
// excluded — retrying those with a different payload buys nothing.
func reasoningRejectRelevantStatus(status int) bool {
	switch status {
	case http.StatusBadRequest, http.StatusUnprocessableEntity,
		http.StatusInternalServerError, http.StatusNotImplemented,
		http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// matchReasoningParamErrorForStatus 在 matchReasoningParamError 之上放宽 5xx：
// 部分端点（llama.cpp chat 模板校验、llamaswap 等）遇到非法档位直接 500，
// 错误体只有模板报错原文（如 `Failed to apply chat template: ... 'medium'`
// 或 `reasoning_effort` 取值不在允许集合），不带 error.param / unknown_parameter
// 之类的标准标记。此时仅在 body 明确点名某个思考参数时才认定命中，避免把
// 普通 5xx（"Internal Server Error"）误判成参数问题而反复降级重试。
func matchReasoningParamErrorForStatus(status int, body []byte) (string, bool) {
	if param, ok := matchReasoningParamError(body); ok {
		return param, true
	}
	if status < 500 {
		return "", false
	}
	s := string(body)
	if !strings.Contains(s, "reasoning") && !strings.Contains(s, "thinking") {
		return "", false
	}
	if strings.Contains(s, "reasoning_content") {
		// message 级字段问题，交给 matchReasoningContentFieldError。
		return "", false
	}
	lower := strings.ToLower(s)
	// 5xx 兜底要求：「思考参数名 + 模板/取值类字样」同时出现。
	hint := false
	for _, marker := range []string{"template", "allowed", "unsupported", "not supported", "must be one of", "expected one of", "out of range", "not in"} {
		if strings.Contains(lower, marker) {
			hint = true
			break
		}
	}
	if !hint {
		return "", false
	}
	for _, p := range reasoningParamNames {
		if strings.Contains(s, "'"+p+"'") || strings.Contains(s, `"`+p+`"`) || strings.Contains(s, p) {
			return p, true
		}
	}
	return "", false
}

// matchReasoningContentFieldError 判断错误体是否在拒绝 message 级
// reasoning_content 字段（严格端点/passthrough 网关报「未知字段/不允许多余字段」）。
// 命中后 provider 会剥掉历史里的 reasoning_content 并停止回传后重发——这是
// openai_compat 端点的安全阀：Qwen 系模板需要回传，严格端点则 400。
func matchReasoningContentFieldError(body []byte) bool {
	s := string(body)
	if !strings.Contains(s, "reasoning_content") {
		return false
	}
	lower := strings.ToLower(s)
	for _, marker := range []string{
		"unknown", "unrecognized", "not permitted", "not allowed", "unsupported",
		"not supported", "extra", "unexpected", "invalid", "additional propert",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func strPtr(s string) *string { return &s }
