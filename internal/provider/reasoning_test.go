package provider

import (
	"encoding/json"
	"strings"
	"testing"
)

func marshalReasoningBody(t *testing.T, presetType, wireType, mode string) map[string]any {
	t.Helper()
	body := &oaiRequest{Model: "test", Messages: []oaiMessage{{Role: "user", Content: "hi"}}}
	applyOpenAIReasoning(body, presetType, wireType, mode)
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// ── MiMo：thinking.type enabled/disabled + budget_tokens 分档 ────────────────

func TestApplyOpenAIReasoning_MiMo(t *testing.T) {
	off := marshalReasoningBody(t, "mimo", "openai_compat", "none")
	thinking, ok := off["thinking"].(map[string]any)
	if !ok || thinking["type"] != "disabled" {
		t.Fatalf("off: thinking = %#v", off["thinking"])
	}
	if _, has := off["reasoning"]; has {
		t.Fatalf("off: should not set reasoning: %#v", off)
	}

	// 低/中/高映射 budget_tokens 4096/8192/16384（全局档位表，JSON 数字解码为 float64）
	cases := []struct {
		mode string
		want float64
	}{
		{"low", 4096},
		{"medium", 8192},
		{"high", 16384},
	}
	for _, tc := range cases {
		on := marshalReasoningBody(t, "mimo", "openai_compat", tc.mode)
		thinking, ok = on["thinking"].(map[string]any)
		if !ok || thinking["type"] != "enabled" {
			t.Fatalf("%s: thinking = %#v", tc.mode, on["thinking"])
		}
		if thinking["budget_tokens"] != tc.want {
			t.Fatalf("%s: budget_tokens = %#v, want %v", tc.mode, thinking["budget_tokens"], tc.want)
		}
	}
}

// ── llama.cpp：reasoning_effort + reasoning_budget_tokens 分档 ────────────────

func TestApplyOpenAIReasoning_LlamaCpp(t *testing.T) {
	off := marshalReasoningBody(t, "llamacpp", "openai_compat", "none")
	if off["reasoning_effort"] != "none" {
		t.Fatalf("off: reasoning_effort = %#v", off["reasoning_effort"])
	}
	kwargs, ok := off["chat_template_kwargs"].(map[string]any)
	if !ok || kwargs["enable_thinking"] != false {
		t.Fatalf("off: chat_template_kwargs = %#v", off["chat_template_kwargs"])
	}
	if _, has := off["reasoning_budget_tokens"]; has {
		t.Fatalf("off: should not send reasoning_budget_tokens: %#v", off)
	}
	if _, has := off["max_tokens"]; has {
		t.Fatalf("off: should not override max_tokens: %#v", off)
	}

	// 低/中/高：reasoning_effort 收敛到模板普遍接受的 low/high（中档上抬为
	// high——Qwen 系模板 caps 不认 medium，下发会 400/500）+ reasoning_budget_tokens
	// 4K/8K/16K（全局档位表）；max_tokens / max_completion_tokens 由
	// output_limit 层统一设置，reasoning 层不覆盖
	cases := []struct {
		mode   string
		effort string
		budget float64
	}{
		{"low", "low", 4096},
		{"medium", "high", 8192},
		{"high", "high", 16384},
	}
	for _, tc := range cases {
		on := marshalReasoningBody(t, "llamacpp", "openai_compat", tc.mode)
		if on["reasoning_effort"] != tc.effort {
			t.Errorf("%s: reasoning_effort = %#v, want %q", tc.mode, on["reasoning_effort"], tc.effort)
		}
		if on["reasoning_budget_tokens"] != tc.budget {
			t.Errorf("%s: reasoning_budget_tokens = %#v, want %v", tc.mode, on["reasoning_budget_tokens"], tc.budget)
		}
		if _, has := on["max_tokens"]; has {
			t.Errorf("%s: should not override max_tokens: %#v", tc.mode, on)
		}
		if _, has := on["max_completion_tokens"]; has {
			t.Errorf("%s: should not override max_completion_tokens: %#v", tc.mode, on)
		}
		kwargs, ok := on["chat_template_kwargs"].(map[string]any)
		if !ok || kwargs["enable_thinking"] != true {
			t.Errorf("%s: chat_template_kwargs = %#v", tc.mode, on["chat_template_kwargs"])
		}
	}

	// 档位切换无残留：low → none 后预算字段应被清空
	body := &oaiRequest{Model: "test"}
	applyOpenAIReasoning(body, "llamacpp", "openai_compat", "low")
	applyOpenAIReasoning(body, "llamacpp", "openai_compat", "none")
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if _, has := out["reasoning_budget_tokens"]; has {
		t.Fatalf("switch to none: reasoning_budget_tokens should be cleared: %s", raw)
	}
	if out["reasoning_effort"] != "none" {
		t.Fatalf("switch to none: reasoning_effort = %#v", out["reasoning_effort"])
	}
}

// ── Bailian / 百炼：enable_thinking boolean ────────────────────────────────

func TestApplyOpenAIReasoning_Bailian(t *testing.T) {
	on := marshalReasoningBody(t, "bailian", "openai_compat", "medium")
	if on["enable_thinking"] != true {
		t.Fatalf("enable_thinking = %#v", on["enable_thinking"])
	}

	off := marshalReasoningBody(t, "bailian", "openai_compat", "none")
	if off["enable_thinking"] != false {
		t.Fatalf("off: enable_thinking = %#v", off["enable_thinking"])
	}
}

// ── Qwen（同百炼）：enable_thinking boolean ────────────────────────────────

func TestApplyOpenAIReasoning_Qwen(t *testing.T) {
	on := marshalReasoningBody(t, "qwen", "openai_compat", "high")
	if on["enable_thinking"] != true {
		t.Fatalf("enable_thinking = %#v", on["enable_thinking"])
	}

	off := marshalReasoningBody(t, "qwen", "openai_compat", "none")
	if off["enable_thinking"] != false {
		t.Fatalf("off: enable_thinking = %#v", off["enable_thinking"])
	}
}

// ── DeepSeek：thinking.type + reasoning_effort ─────────────────────────────

func TestApplyOpenAIReasoning_DeepSeek(t *testing.T) {
	off := marshalReasoningBody(t, "deepseek", "openai_compat", "none")
	thinking, ok := off["thinking"].(map[string]any)
	if !ok || thinking["type"] != "disabled" {
		t.Fatalf("off: thinking = %#v", off["thinking"])
	}

	on := marshalReasoningBody(t, "deepseek", "openai_compat", "low")
	thinking, ok = on["thinking"].(map[string]any)
	if !ok || thinking["type"] != "enabled" {
		t.Fatalf("on: thinking = %#v", on["thinking"])
	}
	if on["reasoning_effort"] != "low" {
		t.Fatalf("on: reasoning_effort = %#v", on["reasoning_effort"])
	}

	// medium 映射为 high
	on = marshalReasoningBody(t, "deepseek", "openai_compat", "medium")
	if on["reasoning_effort"] != "high" {
		t.Fatalf("medium→high: reasoning_effort = %#v", on["reasoning_effort"])
	}
}

// ── Volcengine（字节方舟）：同 DeepSeek 格式 ───────────────────────────────

func TestApplyOpenAIReasoning_Volcengine(t *testing.T) {
	off := marshalReasoningBody(t, "volcengine", "openai_compat", "none")
	thinking, ok := off["thinking"].(map[string]any)
	if !ok || thinking["type"] != "disabled" {
		t.Fatalf("off: thinking = %#v", off["thinking"])
	}

	on := marshalReasoningBody(t, "volcengine", "openai_compat", "high")
	thinking, ok = on["thinking"].(map[string]any)
	if !ok || thinking["type"] != "enabled" {
		t.Fatalf("on: thinking = %#v", on["thinking"])
	}
	if on["reasoning_effort"] != "high" {
		t.Fatalf("on: reasoning_effort = %#v", on["reasoning_effort"])
	}
}

// ── MiniMax：thinking.type adaptive / disabled ─────────────────────────────

func TestApplyOpenAIReasoning_Minimax(t *testing.T) {
	off := marshalReasoningBody(t, "minimax", "openai_compat", "none")
	thinking, ok := off["thinking"].(map[string]any)
	if !ok || thinking["type"] != "disabled" {
		t.Fatalf("off: thinking = %#v", off["thinking"])
	}

	on := marshalReasoningBody(t, "minimax", "openai_compat", "high")
	thinking, ok = on["thinking"].(map[string]any)
	if !ok || thinking["type"] != "adaptive" {
		t.Fatalf("on: thinking = %#v", on["thinking"])
	}
}

// ── 腾讯混元：reasoning_effort string ──────────────────────────────────────

func TestApplyOpenAIReasoning_Tencent(t *testing.T) {
	off := marshalReasoningBody(t, "tencent", "openai_compat", "none")
	if off["reasoning_effort"] != "none" {
		t.Fatalf("off: reasoning_effort = %#v", off["reasoning_effort"])
	}

	on := marshalReasoningBody(t, "tencent", "openai_compat", "high")
	if on["reasoning_effort"] != "high" {
		t.Fatalf("on: reasoning_effort = %#v", on["reasoning_effort"])
	}
}

// ── 华为云：reasoning_effort string ────────────────────────────────────────

func TestApplyOpenAIReasoning_Huawei(t *testing.T) {
	off := marshalReasoningBody(t, "huawei", "openai_compat", "none")
	if off["reasoning_effort"] != "none" {
		t.Fatalf("off: reasoning_effort = %#v", off["reasoning_effort"])
	}

	on := marshalReasoningBody(t, "huawei", "openai_compat", "low")
	if on["reasoning_effort"] != "low" {
		t.Fatalf("on: reasoning_effort = %#v", on["reasoning_effort"])
	}
}

// ── 百度千帆：reasoning_effort string ──────────────────────────────────────

func TestApplyOpenAIReasoning_Qianfan(t *testing.T) {
	off := marshalReasoningBody(t, "qianfan", "openai_compat", "none")
	if off["reasoning_effort"] != "none" {
		t.Fatalf("off: reasoning_effort = %#v", off["reasoning_effort"])
	}

	on := marshalReasoningBody(t, "qianfan", "openai_compat", "medium")
	if on["reasoning_effort"] != "medium" {
		t.Fatalf("on: reasoning_effort = %#v", on["reasoning_effort"])
	}
}

// ── 智谱：reasoning_effort string ──────────────────────────────────────────

func TestApplyOpenAIReasoning_Zhipu(t *testing.T) {
	off := marshalReasoningBody(t, "zhipu", "openai_compat", "none")
	if off["reasoning_effort"] != "none" {
		t.Fatalf("off: reasoning_effort = %#v", off["reasoning_effort"])
	}

	on := marshalReasoningBody(t, "zhipu", "openai_compat", "high")
	if on["reasoning_effort"] != "high" {
		t.Fatalf("on: reasoning_effort = %#v", on["reasoning_effort"])
	}
}

// ── 阶跃星辰：reasoning_effort string ──────────────────────────────────────

func TestApplyOpenAIReasoning_Stepfun(t *testing.T) {
	off := marshalReasoningBody(t, "stepfun", "openai_compat", "none")
	if off["reasoning_effort"] != "none" {
		t.Fatalf("off: reasoning_effort = %#v", off["reasoning_effort"])
	}

	on := marshalReasoningBody(t, "stepfun", "openai_compat", "low")
	if on["reasoning_effort"] != "low" {
		t.Fatalf("on: reasoning_effort = %#v", on["reasoning_effort"])
	}
}

// ── 商汤 SenseNova：reasoning_effort string ────────────────────────────────

func TestApplyOpenAIReasoning_Sensenova(t *testing.T) {
	off := marshalReasoningBody(t, "sensenova", "openai_compat", "none")
	if off["reasoning_effort"] != "none" {
		t.Fatalf("off: reasoning_effort = %#v", off["reasoning_effort"])
	}

	on := marshalReasoningBody(t, "sensenova", "openai_compat", "high")
	if on["reasoning_effort"] != "high" {
		t.Fatalf("on: reasoning_effort = %#v", on["reasoning_effort"])
	}
}

// ── 讯飞星辰：reasoning_effort string ──────────────────────────────────────

func TestApplyOpenAIReasoning_Iflytek(t *testing.T) {
	off := marshalReasoningBody(t, "iflytek", "openai_compat", "none")
	if off["reasoning_effort"] != "none" {
		t.Fatalf("off: reasoning_effort = %#v", off["reasoning_effort"])
	}

	on := marshalReasoningBody(t, "iflytek", "openai_compat", "medium")
	if on["reasoning_effort"] != "medium" {
		t.Fatalf("on: reasoning_effort = %#v", on["reasoning_effort"])
	}
}

// ── 天翼云：reasoning_effort string ────────────────────────────────────────

func TestApplyOpenAIReasoning_Ctyun(t *testing.T) {
	off := marshalReasoningBody(t, "ctyun", "openai_compat", "none")
	if off["reasoning_effort"] != "none" {
		t.Fatalf("off: reasoning_effort = %#v", off["reasoning_effort"])
	}

	on := marshalReasoningBody(t, "ctyun", "openai_compat", "high")
	if on["reasoning_effort"] != "high" {
		t.Fatalf("on: reasoning_effort = %#v", on["reasoning_effort"])
	}
}

// ── 中国移动：reasoning_effort string ──────────────────────────────────────

func TestApplyOpenAIReasoning_ChinaMobile(t *testing.T) {
	off := marshalReasoningBody(t, "chinamobile", "openai_compat", "none")
	if off["reasoning_effort"] != "none" {
		t.Fatalf("off: reasoning_effort = %#v", off["reasoning_effort"])
	}

	on := marshalReasoningBody(t, "chinamobile", "openai_compat", "low")
	if on["reasoning_effort"] != "low" {
		t.Fatalf("on: reasoning_effort = %#v", on["reasoning_effort"])
	}
}

// ── 中国联通：reasoning_effort string ──────────────────────────────────────

func TestApplyOpenAIReasoning_Unicom(t *testing.T) {
	off := marshalReasoningBody(t, "unicom", "openai_compat", "none")
	if off["reasoning_effort"] != "none" {
		t.Fatalf("off: reasoning_effort = %#v", off["reasoning_effort"])
	}

	on := marshalReasoningBody(t, "unicom", "openai_compat", "medium")
	if on["reasoning_effort"] != "medium" {
		t.Fatalf("on: reasoning_effort = %#v", on["reasoning_effort"])
	}
}

// ── 九章云极：reasoning_effort string ──────────────────────────────────────

func TestApplyOpenAIReasoning_Datacanvas(t *testing.T) {
	off := marshalReasoningBody(t, "datacanvas", "openai_compat", "none")
	if off["reasoning_effort"] != "none" {
		t.Fatalf("off: reasoning_effort = %#v", off["reasoning_effort"])
	}

	on := marshalReasoningBody(t, "datacanvas", "openai_compat", "high")
	if on["reasoning_effort"] != "high" {
		t.Fatalf("on: reasoning_effort = %#v", on["reasoning_effort"])
	}
}

// ── 自定义 OpenAI 兼容：reasoning.effort ──────────────────────────────────

func TestApplyOpenAIReasoning_CustomOpenAI(t *testing.T) {
	off := marshalReasoningBody(t, "", WireOpenAICompat, "none")
	reasoning, ok := off["reasoning"].(map[string]any)
	if !ok || reasoning["effort"] != "none" {
		t.Fatalf("off: reasoning = %#v", off["reasoning"])
	}

	on := marshalReasoningBody(t, "", WireOpenAICompat, "low")
	reasoning, ok = on["reasoning"].(map[string]any)
	if !ok || reasoning["effort"] != "low" {
		t.Fatalf("on: reasoning = %#v", on["reasoning"])
	}
}

// ── 未知 presetType 走 openai_compat fallback ────────────────────────────

func TestApplyOpenAIReasoning_UnknownPresetFallback(t *testing.T) {
	off := marshalReasoningBody(t, "unknown_vendor", WireOpenAICompat, "none")
	reasoning, ok := off["reasoning"].(map[string]any)
	if !ok || reasoning["effort"] != "none" {
		t.Fatalf("off fallback: reasoning = %#v", off["reasoning"])
	}

	on := marshalReasoningBody(t, "unknown_vendor", WireOpenAICompat, "high")
	reasoning, ok = on["reasoning"].(map[string]any)
	if !ok || reasoning["effort"] != "high" {
		t.Fatalf("on fallback: reasoning = %#v", on["reasoning"])
	}
}

// ── ReasoningUIFor 映射完整性 ─────────────────────────────────────────────

// ── 新增厂商（LongCat/PPIO/七牛云/Gemini/xAI/Mistral/Perplexity/Cohere/NVIDIA）：
// reasoning_effort 扁平字段，思考强度 low/medium/high 透传 ─────────────────
func TestApplyOpenAIReasoning_EffortFieldPresets(t *testing.T) {
	presets := []string{"longcat", "ppio", "qiniu", "gemini", "xai", "mistral", "perplexity", "cohere", "nvidia",
		"moonshot", "baichuan", "agnes", "siliconflow", "together", "fireworks", "cerebras"}
	for _, preset := range presets {
		off := marshalReasoningBody(t, preset, "openai_compat", "none")
		if off["reasoning_effort"] != "none" {
			t.Errorf("%s off: reasoning_effort = %#v, want \"none\"", preset, off["reasoning_effort"])
		}
		if _, has := off["thinking"]; has {
			t.Errorf("%s off: should not set thinking: %#v", preset, off)
		}
		if _, has := off["reasoning"]; has {
			t.Errorf("%s off: should not set reasoning object: %#v", preset, off)
		}
		for _, level := range []string{"low", "medium", "high"} {
			on := marshalReasoningBody(t, preset, "openai_compat", level)
			if on["reasoning_effort"] != level {
				t.Errorf("%s on(%s): reasoning_effort = %#v, want %q", preset, level, on["reasoning_effort"], level)
			}
			if _, has := on["enable_thinking"]; has {
				t.Errorf("%s on: should not set enable_thinking: %#v", preset, on)
			}
		}
	}
}

// ── Groq/DeepInfra：reasoning_effort 档位 + reasoning_format:"parsed" 强制
// 思考与正文分字段返回（思考进独立字段而非内联进 content）─────────────────
func TestApplyOpenAIReasoning_ReasoningFormatParsed(t *testing.T) {
	for _, preset := range []string{"groq", "deepinfra"} {
		off := marshalReasoningBody(t, preset, "openai_compat", "none")
		if off["reasoning_effort"] != "none" {
			t.Errorf("%s off: reasoning_effort = %#v, want \"none\"", preset, off["reasoning_effort"])
		}
		if off["reasoning_format"] != "parsed" {
			t.Errorf("%s off: reasoning_format = %#v, want \"parsed\"", preset, off["reasoning_format"])
		}
		for _, level := range []string{"low", "medium", "high"} {
			on := marshalReasoningBody(t, preset, "openai_compat", level)
			if on["reasoning_effort"] != level {
				t.Errorf("%s on(%s): reasoning_effort = %#v, want %q", preset, level, on["reasoning_effort"], level)
			}
			if on["reasoning_format"] != "parsed" {
				t.Errorf("%s on(%s): reasoning_format = %#v, want \"parsed\"", preset, level, on["reasoning_format"])
			}
			if _, has := on["reasoning"]; has {
				t.Errorf("%s on: should not set reasoning object: %#v", preset, on)
			}
		}
	}
}

// reasoning_format 被端点拒绝时须被识别为思考参数（进入降级链），而非当成
// 普通 400 直接失败。
func TestMatchReasoningParamError_ReasoningFormat(t *testing.T) {
	cases := []string{
		`{"error":{"message":"Unknown parameter: 'reasoning_format'","param":"reasoning_format","code":"unknown_parameter"}}`,
		`{"error":{"message":"Unknown parameter: 'reasoning_format'.","code":"unknown_parameter"}}`,
	}
	for _, body := range cases {
		if param, ok := matchReasoningParamError([]byte(body)); !ok {
			t.Errorf("matchReasoningParamError(%s) = (_, false), want match", body)
		} else if param != "reasoning_format" {
			t.Errorf("matchReasoningParamError(%s) = (%q, true), want reasoning_format", body, param)
		}
	}
}

// clearOpenAIReasoningFields 必须连同 reasoning_format 一起清空，降级后
// 不残留被拒字段。
func TestClearOpenAIReasoningFields_ClearsReasoningFormat(t *testing.T) {
	body := &oaiRequest{}
	applyReasoningFormatParsed(body, "high")
	clearOpenAIReasoningFields(body)
	if body.ReasoningFormat != nil {
		t.Errorf("reasoning_format not cleared: %#v", *body.ReasoningFormat)
	}
}

func TestReasoningUIFor_AllPresets(t *testing.T) {
	// Toggle 类型厂商
	toggleVendors := []string{"qwen", "bailian", "minimax"}
	for _, v := range toggleVendors {
		if ui := ReasoningUIFor(v); ui != ReasoningUIToggle {
			t.Errorf("ReasoningUIFor(%q) = %q, want %q", v, ui, ReasoningUIToggle)
		}
	}

	// Effort 类型厂商
	effortVendors := []string{
		"mimo", "llamacpp",
		"deepseek", "volcengine", "qianfan", "zhipu", "stepfun",
		"tencent", "huawei", "sensenova", "iflytek", "ctyun",
		"chinamobile", "unicom", "datacanvas",
		"moonshot", "baichuan", "agnes", "longcat",
		"siliconflow", "groq", "together", "fireworks", "deepinfra", "cerebras",
		"ppio", "qiniu",
		"gemini", "xai", "mistral", "perplexity", "cohere", "nvidia",
		"modelbest", "antling", "ai360", "scnet",
		"opencode", "opencodego",
		WireOpenAICompat,
	}
	for _, v := range effortVendors {
		if ui := ReasoningUIFor(v); ui != ReasoningUIEffort {
			t.Errorf("ReasoningUIFor(%q) = %q, want %q", v, ui, ReasoningUIEffort)
		}
	}
}

// ── OpenAI 官方端点识别 ───────────────────────────────────────────────────

func TestIsOfficialOpenAIEndpoint(t *testing.T) {
	cases := []struct {
		id, baseURL string
		want        bool
	}{
		{"openai", "https://api.openai.com/v1", true},
		{"openai", "", true}, // id 优先
		{"custom/foo", "https://api.openai.com/v1", true},
		{"custom/foo", "https://api.openai.com/v1/", true},
		{"custom/foo", "API.OPENAI.COM/v1", true},
		{"custom/foo", "http://api.openai.com/v1", true},
		{"custom/foo", "https://api.openai.com.evil.com/v1", false},
		{"custom/foo", "https://relay.example.com/openai/v1", false},
		{"openrouter", "https://openrouter.ai/api/v1", false},
		{"custom/foo", "", false},
	}
	for _, c := range cases {
		if got := isOfficialOpenAIEndpoint(c.id, c.baseURL); got != c.want {
			t.Errorf("isOfficialOpenAIEndpoint(%q, %q) = %v, want %v", c.id, c.baseURL, got, c.want)
		}
	}
}

// ── OpenAI 官方格式：仅 reasoning_effort 字符串 ────────────────────────────

func TestApplyOpenAIReasoningEffortOnly(t *testing.T) {
	on := marshalReasoningBody(t, "", WireOpenAICompat, "low") // 先污染字段
	_ = on

	body := &oaiRequest{Model: "test", Messages: []oaiMessage{{Role: "user", Content: "hi"}}}
	applyOpenAICompatReasoning(body, "low") // 先按 compat 写入 reasoning 对象
	applyOpenAIReasoningEffortOnly(body, "medium")
	raw, _ := json.Marshal(body)
	var out map[string]any
	json.Unmarshal(raw, &out)
	if out["reasoning_effort"] != "medium" {
		t.Fatalf("on: reasoning_effort = %#v", out["reasoning_effort"])
	}
	if _, has := out["reasoning"]; has {
		t.Fatalf("on: reasoning object should be cleared: %#v", out)
	}

	// none 不发送任何字段（官方无显式禁用参数）
	applyOpenAIReasoningEffortOnly(body, "none")
	raw, _ = json.Marshal(body)
	out = map[string]any{}
	json.Unmarshal(raw, &out)
	if _, has := out["reasoning_effort"]; has {
		t.Fatalf("none: reasoning_effort should be omitted: %#v", out)
	}
	if _, has := out["reasoning"]; has {
		t.Fatalf("none: reasoning should be omitted: %#v", out)
	}
}

// ── 未知参数错误识别 ─────────────────────────────────────────────────────

func TestMatchReasoningParamError(t *testing.T) {
	cases := []struct {
		body    string
		wantOK  bool
		wantPar string
	}{
		// OpenAI 官方报错体（用户实际遇到的）
		{`{"error":{"message":"Unknown parameter: 'reasoning'.","type":"invalid_request_error","param":"reasoning","code":"unknown_parameter"}}`, true, "reasoning"},
		// reasoning_effort 值非法（如 o 系列拒绝 "none"）
		{`{"error":{"message":"Invalid value: 'none'","type":"invalid_request_error","param":"reasoning_effort","code":"invalid_value"}}`, true, "reasoning_effort"},
		// 厂商字段被拒
		{`{"error":{"message":"Unknown parameter: 'thinking'","type":"invalid_request_error","param":"thinking","code":"unknown_parameter"}}`, true, "thinking"},
		{`{"error":{"param":"enable_thinking","code":"unknown_parameter"}}`, true, "enable_thinking"},
		// 无 param 字段，文本兜底
		{`{"error":{"message":"Unknown parameter: 'reasoning_effort'.","code":"unknown_parameter"}}`, true, "reasoning_effort"},
		// 无关错误
		{`{"error":{"message":"Invalid API key","type":"invalid_request_error"}}`, false, ""},
		{`{"error":{"message":"model not found","param":"model"}}`, false, ""},
		{`{"error":{"message":"rate limited"}}`, false, ""},
	}
	for _, c := range cases {
		par, ok := matchReasoningParamError([]byte(c.body))
		if ok != c.wantOK || par != c.wantPar {
			t.Errorf("matchReasoningParamError(%s) = (%q, %v), want (%q, %v)", c.body, par, ok, c.wantPar, c.wantOK)
		}
	}
}

// ── 降级级别推进 ─────────────────────────────────────────────────────────

func TestDowngradeReasoning(t *testing.T) {
	p := &OpenAIProvider{id: "custom/relay"}

	// reasoning 对象被拒：降到 level 1（reasoning_effort）
	if !p.downgradeReasoning("reasoning") || p.reasoningFallback.Load() != 1 {
		t.Fatalf("reasoning → level = %d, want 1", p.reasoningFallback.Load())
	}
	// reasoning_effort 被拒：直接降到 level 2（不发）
	if !p.downgradeReasoning("reasoning_effort") || p.reasoningFallback.Load() != 2 {
		t.Fatalf("reasoning_effort → level = %d, want 2", p.reasoningFallback.Load())
	}
	// 已最低：不再重试
	if p.downgradeReasoning("reasoning") {
		t.Fatal("level 2 should not downgrade further")
	}

	// reasoning_effort 在 level 0 直接跳到 2（换格式无意义）
	p2 := &OpenAIProvider{id: "custom/relay"}
	if !p2.downgradeReasoning("reasoning_effort") || p2.reasoningFallback.Load() != 2 {
		t.Fatalf("effort@0 → level = %d, want 2", p2.reasoningFallback.Load())
	}

	// thinking 被拒：先试 reasoning_effort
	p3 := &OpenAIProvider{id: "custom/relay"}
	if !p3.downgradeReasoning("thinking") || p3.reasoningFallback.Load() != 1 {
		t.Fatalf("thinking → level = %d, want 1", p3.reasoningFallback.Load())
	}
}

// ── applyReasoningCompat：官方域名与降级级别 ─────────────────────────────

func marshalCompatBody(t *testing.T, p *OpenAIProvider, mode string) map[string]any {
	t.Helper()
	body := &oaiRequest{Model: "test", Messages: []oaiMessage{{Role: "user", Content: "hi"}}}
	p.applyReasoningCompat(body, mode)
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestApplyReasoningCompat_OfficialEndpoint(t *testing.T) {
	// 自定义 provider 指向 OpenAI 官方域名：直接用 reasoning_effort
	p := &OpenAIProvider{id: "custom/official", baseURL: "https://api.openai.com/v1"}
	on := marshalCompatBody(t, p, "high")
	if on["reasoning_effort"] != "high" {
		t.Fatalf("official on: reasoning_effort = %#v", on["reasoning_effort"])
	}
	if _, has := on["reasoning"]; has {
		t.Fatalf("official on: reasoning object should not be set: %#v", on)
	}

	off := marshalCompatBody(t, p, "none")
	if _, has := off["reasoning_effort"]; has {
		t.Fatalf("official none: reasoning_effort should be omitted: %#v", off)
	}
}

func TestApplyReasoningCompat_FallbackLevels(t *testing.T) {
	// 中转域名默认发 reasoning 对象（现状保持，兼容 OpenRouter 类网关）
	p := &OpenAIProvider{id: "custom/relay", baseURL: "https://relay.example.com/v1"}
	out := marshalCompatBody(t, p, "low")
	reasoning, ok := out["reasoning"].(map[string]any)
	if !ok || reasoning["effort"] != "low" {
		t.Fatalf("level0: reasoning = %#v", out["reasoning"])
	}

	// level 1：reasoning_effort 字符串
	p.reasoningFallback.Store(1)
	out = marshalCompatBody(t, p, "low")
	if out["reasoning_effort"] != "low" {
		t.Fatalf("level1: reasoning_effort = %#v", out["reasoning_effort"])
	}
	if _, has := out["reasoning"]; has {
		t.Fatalf("level1: reasoning should be cleared: %#v", out)
	}

	// level 2：全部不发
	p.reasoningFallback.Store(2)
	out = marshalCompatBody(t, p, "low")
	if _, has := out["reasoning_effort"]; has {
		t.Fatalf("level2: reasoning_effort should be omitted: %#v", out)
	}
	if _, has := out["reasoning"]; has {
		t.Fatalf("level2: reasoning should be omitted: %#v", out)
	}
}

// ── reasoning_content 历史回传 ────────────────────────────────────────────────

// TestReasoningHistoryReplay 回归：assistant 消息的思考以 reasoning_content
// 字段回传（MiMo/DeepSeek/llama.cpp-Qwen 系多轮重放强制要求）。nil 表示端点
// 不认识该字段、整字段省略（严格校验的端点对未知字段直接 400）；指针非 nil
// 时空串也会序列化出来——DeepSeek thinking 模式缺字段即 400。
func TestReasoningHistoryReplay(t *testing.T) {
	thinking := "思考内容"
	raw, err := json.Marshal(oaiMessage{Role: "assistant", ReasoningContent: &thinking})
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out["reasoning_content"] != "思考内容" {
		t.Fatalf("reasoning_content = %#v", out["reasoning_content"])
	}

	// nil：不回传时整字段缺席
	raw, _ = json.Marshal(oaiMessage{Role: "assistant", Content: "答案"})
	if strings.Contains(string(raw), "reasoning_content") {
		t.Fatalf("nil reasoning must be omitted: %s", raw)
	}

	// 空串：显式发送（DeepSeek thinking 模式缺字段 400）
	empty := ""
	raw, _ = json.Marshal(oaiMessage{Role: "assistant", Content: "答案", ReasoningContent: &empty})
	if !strings.Contains(string(raw), `"reasoning_content":""`) {
		t.Fatalf("empty reasoning must be sent explicitly: %s", raw)
	}

	// 名单：MiMo/DeepSeek/llama.cpp 系必须回传；其余 preset 默认不回传
	for _, preset := range []string{"mimo", "deepseek", "volcengine", "llamacpp", WireOpenAICompat} {
		if !reasoningHistoryPresets[preset] {
			t.Fatalf("preset %q must replay reasoning_content", preset)
		}
	}
	for _, preset := range []string{"openai", "qwen", "minimax", "groq", ""} {
		if reasoningHistoryPresets[preset] {
			t.Fatalf("preset %q must not send reasoning_content (strict endpoints 400)", preset)
		}
	}
}

// TestReasoningContentFor 回传字段取值：白名单内的 assistant 消息即使没有
// 思考内容也返回空串指针（DeepSeek thinking 模式缺字段即 400）；非 assistant
// 或未启用回传时返回 nil（整字段省略）。
func TestReasoningContentFor(t *testing.T) {
	cases := []struct {
		name       string
		role       string
		reasoning  string
		preset     string
		mode       string
		suppressed bool
		wantNil    bool
		want       string
	}{
		{"assistant 有思考", "assistant", "想法", "deepseek", ReasoningContextAuto, false, false, "想法"},
		{"assistant 无思考仍发空串", "assistant", "", "deepseek", ReasoningContextAuto, false, false, ""},
		{"llamacpp 无思考仍发空串", "assistant", "", "llamacpp", ReasoningContextAuto, false, false, ""},
		{"openai_compat 回传（Qwen 系模板防重复输出）", "assistant", "想法", WireOpenAICompat, ReasoningContextAuto, false, false, "想法"},
		{"user 消息不回传", "user", "想法", "deepseek", ReasoningContextAuto, false, true, ""},
		{"off 强制不回传", "assistant", "想法", "deepseek", ReasoningContextOff, false, true, ""},
		{"名单外不回传", "assistant", "想法", "openai", ReasoningContextAuto, false, true, ""},
		{"on 强制回传", "assistant", "", "openai", ReasoningContextOn, false, false, ""},
		{"端点拒绝过该字段后不再回传（即使 on）", "assistant", "想法", "deepseek", ReasoningContextOn, true, true, ""},
	}
	for _, c := range cases {
		got := reasoningContentFor(c.role, c.reasoning, c.preset, c.mode, c.suppressed)
		if c.wantNil {
			if got != nil {
				t.Fatalf("%s: want nil, got %q", c.name, *got)
			}
			continue
		}
		if got == nil {
			t.Fatalf("%s: want %q, got nil", c.name, c.want)
		}
		if *got != c.want {
			t.Fatalf("%s: got %q, want %q", c.name, *got, c.want)
		}
	}
}

// TestShouldReplayReasoning 三态开关：off 强制不装入思考内容，on 强制装入，
// auto/空按端点兼容名单（reasoningHistoryPresets）判断。
func TestShouldReplayReasoning(t *testing.T) {
	cases := []struct {
		preset, mode string
		want         bool
	}{
		{"deepseek", "", true},
		{"deepseek", ReasoningContextAuto, true},
		{"qwen", "", false},
		{"qwen", ReasoningContextAuto, false},
		{"qwen", ReasoningContextOn, true},
		{"deepseek", ReasoningContextOff, false},
		{"", ReasoningContextOn, true},
		{"", ReasoningContextOff, false},
		{"mimo", ReasoningContextOff, false},
	}
	for _, c := range cases {
		if got := shouldReplayReasoning(c.preset, c.mode); got != c.want {
			t.Fatalf("shouldReplayReasoning(%q, %q) = %v, want %v", c.preset, c.mode, got, c.want)
		}
	}
}

// TestReasoningContextSetter 装配链路：BuildCustomProviders 将配置的三态值
// 装入 provider，消息序列化据此决定 reasoning_content 是否进上下文。
func TestReasoningContextSetter(t *testing.T) {
	providers := BuildCustomProviders([]CustomConfig{{
		ID:               "custom/qwen",
		ProviderType:     WireOpenAICompat,
		BaseURL:          "http://192.168.0.100:20100/v1",
		ReasoningContext: ReasoningContextOn,
	}})
	p, ok := providers["custom/qwen"].(*OpenAIProvider)
	if !ok {
		t.Fatalf("expected *OpenAIProvider, got %#v", providers["custom/qwen"])
	}
	if !shouldReplayReasoning(p.presetType, p.reasoningContext) {
		t.Fatal("reasoningContext=on must replay reasoning for openai_compat endpoints")
	}

	providers = BuildCustomProviders([]CustomConfig{{
		ID:               "custom/deepseek",
		ProviderType:     "deepseek",
		BaseURL:          "https://api.deepseek.com",
		ReasoningContext: ReasoningContextOff,
	}})
	p, ok = providers["custom/deepseek"].(*OpenAIProvider)
	if !ok {
		t.Fatalf("expected *OpenAIProvider, got %#v", providers["custom/deepseek"])
	}
	if shouldReplayReasoning(p.presetType, p.reasoningContext) {
		t.Fatal("reasoningContext=off must suppress reasoning replay")
	}
}
