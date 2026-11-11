package provider

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestValidateParamPolicy_OK(t *testing.T) {
	p := &ParamPolicy{
		Drop: []string{"reasoning", "enable_thinking"},
		Set: map[string]any{
			"reasoning_effort": "low",
			"thinking":         map[string]any{"type": "disabled"},
			"temperature":      0.7,
			"stop":             []any{"</s>"},
		},
	}
	if err := ValidateParamPolicy(p); err != nil {
		t.Fatalf("expected valid policy, got %v", err)
	}
}

func TestValidateParamPolicy_ProtectedKeys(t *testing.T) {
	for _, key := range []string{"messages", "stream"} {
		if err := ValidateParamPolicy(&ParamPolicy{Drop: []string{key}}); err == nil {
			t.Errorf("drop of protected key %q must be rejected", key)
		}
		if err := ValidateParamPolicy(&ParamPolicy{Set: map[string]any{key: "x"}}); err == nil {
			t.Errorf("set of protected key %q must be rejected", key)
		}
	}
}

func TestValidateParamPolicy_BadKeys(t *testing.T) {
	if err := ValidateParamPolicy(&ParamPolicy{Drop: []string{"bad-key"}}); err == nil {
		t.Error("invalid drop key must be rejected")
	}
	if err := ValidateParamPolicy(&ParamPolicy{Drop: []string{""}}); err == nil {
		t.Error("empty drop key must be rejected")
	}
	if err := ValidateParamPolicy(&ParamPolicy{Set: map[string]any{"9num": 1}}); err == nil {
		t.Error("invalid set key must be rejected")
	}
	if err := ValidateParamPolicy(&ParamPolicy{Drop: []string{"a", "a"}}); err == nil {
		t.Error("duplicate drop key must be rejected")
	}
	if err := ValidateParamPolicy(&ParamPolicy{Drop: []string{"a"}, Set: map[string]any{"a": 1}}); err == nil {
		t.Error("key both dropped and set must be rejected")
	}
}

func TestNormalizeParamPolicy_TrimsKeys(t *testing.T) {
	out, err := NormalizeParamPolicy(&ParamPolicy{
		Drop: []string{" reasoning "},
		Set:  map[string]any{" temperature": 0.5},
	})
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if len(out.Drop) != 1 || out.Drop[0] != "reasoning" {
		t.Errorf("drop not trimmed: %#v", out.Drop)
	}
	if _, ok := out.Set["temperature"]; !ok {
		t.Errorf("set key not trimmed: %#v", out.Set)
	}
}

func TestApplyParamPolicy_DropSetNested(t *testing.T) {
	body := `{"model":"m","messages":[1],"stream":true,"reasoning":{"effort":"high"},"top_p":0.9}`
	policy := &ParamPolicy{
		Drop: []string{"reasoning", "top_p"},
		Set: map[string]any{
			"thinking":         map[string]any{"type": "disabled"},
			"reasoning_effort": "low",
		},
	}
	out, err := ApplyParamPolicy([]byte(body), policy)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("unmarshal out: %v", err)
	}
	if _, ok := got["reasoning"]; ok {
		t.Error("reasoning should be dropped")
	}
	if _, ok := got["top_p"]; ok {
		t.Error("top_p should be dropped")
	}
	if got["stream"] != true {
		t.Error("stream must be preserved")
	}
	if _, ok := got["messages"]; !ok {
		t.Error("messages must be preserved")
	}
	thinking, ok := got["thinking"].(map[string]any)
	if !ok || thinking["type"] != "disabled" {
		t.Errorf("nested set value not applied: %#v", got["thinking"])
	}
	if got["reasoning_effort"] != "low" {
		t.Errorf("reasoning_effort = %#v", got["reasoning_effort"])
	}
}

func TestApplyParamPolicy_OverridesExisting(t *testing.T) {
	body := `{"model":"m","stream":true,"stream_options":{"include_usage":true},"temperature":1}`
	policy := &ParamPolicy{Set: map[string]any{"stream_options": map[string]any{"include_usage": false}}}
	out, err := ApplyParamPolicy([]byte(body), policy)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("unmarshal out: %v", err)
	}
	so, ok := got["stream_options"].(map[string]any)
	if !ok || so["include_usage"] != false {
		t.Errorf("stream_options not overridden: %#v", got["stream_options"])
	}
}

func TestApplyParamPolicy_NilPolicyNoop(t *testing.T) {
	body := []byte(`{"model":"m"}`)
	out, err := ApplyParamPolicy(body, nil)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if string(out) != string(body) {
		t.Errorf("nil policy must not change body: %s", out)
	}
	out, err = ApplyParamPolicy(body, &ParamPolicy{})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if string(out) != string(body) {
		t.Errorf("empty policy must not change body: %s", out)
	}
}

func TestParamPolicyJSON_RoundTrip(t *testing.T) {
	raw, err := MarshalParamPolicyJSON(&ParamPolicy{Drop: []string{"reasoning"}})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	p, err := ParseParamPolicyJSON(raw)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(p.Drop) != 1 || p.Drop[0] != "reasoning" {
		t.Errorf("round trip mismatch: %#v", p)
	}
	if p, err := ParseParamPolicyJSON("  "); err != nil || p != nil {
		t.Errorf("empty raw should parse to nil, got %#v, %v", p, err)
	}
	if _, err := ParseParamPolicyJSON("{oops"); err == nil {
		t.Error("invalid JSON must error")
	}
	if raw, err := MarshalParamPolicyJSON(&ParamPolicy{}); err != nil || raw != "" {
		t.Errorf("empty policy should marshal to empty string, got %q, %v", raw, err)
	}
}

func TestOpenAIProvider_FinalizeBodyAppliesPolicy(t *testing.T) {
	p := NewCompatibleProvider("custom/x", "k", "http://localhost:1/v1", WireOpenAICompat)
	p.SetParamPolicy(&ParamPolicy{Drop: []string{"reasoning"}})
	body, err := p.finalizeBody([]byte(`{"model":"m","messages":[],"reasoning":{"effort":"high"}}`), map[string]any{"top_p": 0.5})
	if err != nil {
		t.Fatalf("finalize: %v", err)
	}
	if strings.Contains(string(body), "reasoning") {
		t.Errorf("policy drop not applied: %s", body)
	}
	if !strings.Contains(string(body), "top_p") {
		t.Errorf("request params not merged: %s", body)
	}
}
