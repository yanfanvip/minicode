package provider

import (
	"encoding/json"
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

// ── MiMo：thinking.type enabled/disabled + budget_tokens ───────────────────

func TestApplyOpenAIReasoning_MiMo(t *testing.T) {
	off := marshalReasoningBody(t, "mimo", "openai_compat", "none")
	thinking, ok := off["thinking"].(map[string]any)
	if !ok || thinking["type"] != "disabled" {
		t.Fatalf("off: thinking = %#v", off["thinking"])
	}
	if _, has := off["reasoning"]; has {
		t.Fatalf("off: should not set reasoning: %#v", off)
	}

	on := marshalReasoningBody(t, "mimo", "openai_compat", "medium")
	thinking, ok = on["thinking"].(map[string]any)
	if !ok || thinking["type"] != "enabled" {
		t.Fatalf("on: thinking = %#v", on["thinking"])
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

// ── Ollama：reasoning_effort string ────────────────────────────────────────

func TestApplyOpenAIReasoning_Ollama(t *testing.T) {
	off := marshalReasoningBody(t, "ollama", "ollama", "none")
	if off["reasoning_effort"] != "none" {
		t.Fatalf("off: reasoning_effort = %#v", off["reasoning_effort"])
	}

	on := marshalReasoningBody(t, "ollama", "ollama", "medium")
	if on["reasoning_effort"] != "medium" {
		t.Fatalf("on: reasoning_effort = %#v", on["reasoning_effort"])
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

func TestReasoningUIFor_AllPresets(t *testing.T) {
	// Toggle 类型厂商
	toggleVendors := []string{"qwen", "bailian", "minimax", "mimo", "anthropic", WireAnthropicCompat}
	for _, v := range toggleVendors {
		if ui := ReasoningUIFor(v); ui != ReasoningUIToggle {
			t.Errorf("ReasoningUIFor(%q) = %q, want %q", v, ui, ReasoningUIToggle)
		}
	}

	// Effort 类型厂商
	effortVendors := []string{
		"deepseek", "volcengine", "qianfan", "zhipu", "stepfun",
		"tencent", "huawei", "sensenova", "iflytek", "ctyun",
		"chinamobile", "unicom", "datacanvas",
		"ollama", WireOpenAICompat,
	}
	for _, v := range effortVendors {
		if ui := ReasoningUIFor(v); ui != ReasoningUIEffort {
			t.Errorf("ReasoningUIFor(%q) = %q, want %q", v, ui, ReasoningUIEffort)
		}
	}
}
