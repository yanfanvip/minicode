package provider

import (
	"encoding/json"
	"testing"
)

func TestValidateRequestParams_OK(t *testing.T) {
	err := ValidateRequestParams(map[string]any{
		"temperature": 0.7,
		"top_p":       0.9,
		"min_p":       0.05,
		"stop":        []any{"\n\n", "END"},
		"foo":         "bar",
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestValidateRequestParams_Reserved(t *testing.T) {
	for _, key := range []string{"messages", "reasoning_format", "reasoning_budget_tokens", "chat_template_kwargs"} {
		err := ValidateRequestParams(map[string]any{key: "x"})
		if err == nil {
			t.Errorf("expected error for reserved key %q", key)
		}
	}
}

func TestValidateRequestParams_BadType(t *testing.T) {
	err := ValidateRequestParams(map[string]any{"flag": true})
	if err == nil {
		t.Fatal("expected error for bool")
	}
}

func TestMergeRequestBody_OverridesSamplingKeepsCore(t *testing.T) {
	base := oaiRequest{
		Model:            "m",
		Stream:           true,
		Temperature:      0,
		FrequencyPenalty: 0.2,
		PresencePenalty:  0.2,
		Messages:         []oaiMessage{{Role: "user", Content: "hi"}},
	}
	raw, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	merged, err := MergeRequestBody(raw, map[string]any{
		"frequency_penalty": 0.5,
		"top_p":             0.9,
		"min_p":             0.05,
		"model":             "hacked",
		"messages":          "nope",
	})
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(merged, &out); err != nil {
		t.Fatal(err)
	}
	if out["model"] != "m" {
		t.Fatalf("model overwritten: %v", out["model"])
	}
	if out["frequency_penalty"].(float64) != 0.5 {
		t.Fatalf("frequency_penalty: %v", out["frequency_penalty"])
	}
	if out["top_p"].(float64) != 0.9 {
		t.Fatalf("top_p: %v", out["top_p"])
	}
	if out["min_p"].(float64) != 0.05 {
		t.Fatalf("min_p: %v", out["min_p"])
	}
	if _, ok := out["messages"].([]any); !ok {
		t.Fatalf("messages should remain array, got %T", out["messages"])
	}
}

func TestMergeRequestBody_EmptyParams(t *testing.T) {
	in := []byte(`{"model":"m","stream":true}`)
	out, err := MergeRequestBody(in, nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != string(in) {
		t.Fatalf("expected unchanged, got %s", out)
	}
}

func TestApplyBuiltinSamplingToRequest(t *testing.T) {
	req := &StreamRequest{
		RequestParams: map[string]any{
			"temperature":       0.3,
			"frequency_penalty": 0.8,
		},
	}
	ApplyBuiltinSamplingToRequest(req)
	if req.Temperature != 0.3 {
		t.Fatalf("temperature=%v", req.Temperature)
	}
	if req.FrequencyPenalty != 0.8 {
		t.Fatalf("frequency_penalty=%v", req.FrequencyPenalty)
	}
	if req.PresencePenalty != 0 {
		t.Fatalf("presence_penalty should remain unset, got %v", req.PresencePenalty)
	}
}
