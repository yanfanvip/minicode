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
