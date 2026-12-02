package agent

import (
	"encoding/json"
	"testing"
)

func TestPreviewToolInput_CompleteJSON(t *testing.T) {
	in := json.RawMessage(`{"command":"ls -la"}`)
	got := previewToolInput(in)
	if !json.Valid(got) || string(got) != string(in) {
		t.Fatalf("complete JSON should pass through, got %s", got)
	}
}

func TestPreviewToolInput_RepairTruncatedString(t *testing.T) {
	got := previewToolInput(json.RawMessage(`{"command":"line1\nline2`))
	if !json.Valid(got) {
		t.Fatalf("repaired JSON must be valid, got %s", got)
	}
	var obj map[string]string
	if err := json.Unmarshal(got, &obj); err != nil {
		t.Fatalf("unmarshal repaired: %v", err)
	}
	if obj["command"] != "line1\nline2" {
		t.Fatalf("command = %q, want %q", obj["command"], "line1\nline2")
	}
}

func TestPreviewToolInput_RepairNestedBrackets(t *testing.T) {
	got := previewToolInput(json.RawMessage(`{"path":"a.txt","lines":["x","y`))
	if !json.Valid(got) {
		t.Fatalf("repaired JSON must be valid, got %s", got)
	}
	var obj struct {
		Path  string   `json:"path"`
		Lines []string `json:"lines"`
	}
	if err := json.Unmarshal(got, &obj); err != nil {
		t.Fatalf("unmarshal repaired: %v", err)
	}
	if obj.Path != "a.txt" || len(obj.Lines) != 2 || obj.Lines[1] != "y" {
		t.Fatalf("unexpected repaired object: %+v", obj)
	}
}

func TestPreviewToolInput_EscapedQuoteInString(t *testing.T) {
	got := previewToolInput(json.RawMessage(`{"command":"echo \"hi`))
	if !json.Valid(got) {
		t.Fatalf("repaired JSON must be valid, got %s", got)
	}
	var obj map[string]string
	if err := json.Unmarshal(got, &obj); err != nil {
		t.Fatalf("unmarshal repaired: %v", err)
	}
	if obj["command"] != `echo "hi` {
		t.Fatalf("command = %q", obj["command"])
	}
}

func TestPreviewToolInput_UnrepairableFallsBack(t *testing.T) {
	for _, in := range []json.RawMessage{nil, {}, []byte(`[[[`), []byte(`{"a":` + "\x00")} {
		got := previewToolInput(in)
		if !json.Valid(got) {
			t.Fatalf("fallback must be valid JSON, got %s for input %q", got, in)
		}
	}
}

// TestExecuteTool_RejectsInvalidJSONInput 验证入口防御：工具参数不是合法 JSON 时
// 拒绝执行并回传错误（此前 safeToolInput 会把非法参数降级为 {} 继续执行，
// 等于以空参数莫名执行工具——上游 XML tool-call parser 误解析产生的凭空调用
// 几乎必然是非法 JSON 参数，此校验把它们拦在执行之前）。
func TestExecuteTool_RejectsInvalidJSONInput(t *testing.T) {
	lr := &LoopRunner{}
	ctx := t.Context()

	cases := []struct {
		name    string
		input   json.RawMessage
		wantErr bool
	}{
		{"非法 JSON 拒绝", json.RawMessage(`{"cmd": "ls"`), true},
		{"文本碎片拒绝", json.RawMessage(`random text fragment`), true},
		{"截断 JSON 拒绝", json.RawMessage(`{"path":`), true},
		{"合法 JSON 通过", json.RawMessage(`{"path": "a.go"}`), false},
		{"空参数通过", nil, false},
	}
	for _, c := range cases {
		tc := pendingToolCall{CallID: "call_1", Name: "read", Input: c.input}
		_, err := lr.executeTool(ctx, "", "", tc, Agent{}, "", "", false, "", nil)
		if c.wantErr {
			if err == nil {
				t.Errorf("%s: expect error, got nil", c.name)
			}
		} else if err != nil {
			t.Errorf("%s: expect pass-through (no input-validity error), got %v", c.name, err)
		}
	}
}
