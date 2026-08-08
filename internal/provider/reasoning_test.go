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

func TestApplyOpenAIReasoning_Bailian(t *testing.T) {
	on := marshalReasoningBody(t, "bailian", "openai_compat", "medium")
	if on["enable_thinking"] != true {
		t.Fatalf("enable_thinking = %#v", on["enable_thinking"])
	}
}

func TestApplyOpenAIReasoning_CustomOpenAI(t *testing.T) {
	on := marshalReasoningBody(t, "", WireOpenAICompat, "low")
	reasoning, ok := on["reasoning"].(map[string]any)
	if !ok || reasoning["effort"] != "low" {
		t.Fatalf("reasoning = %#v", on["reasoning"])
	}
}
