package agent

import (
	"encoding/json"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/session"
	"github.com/prasenjeet-symon/minicode/internal/tool"
)

func TestDowngradeReasoningMode(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"high", "medium"},
		{"medium", "low"},
		{"low", "none"},
		{"none", "none"},
		{"", "none"},
	}
	for _, tc := range tests {
		if got := downgradeReasoningMode(tc.in); got != tc.want {
			t.Errorf("downgradeReasoningMode(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestToolNeedsSerialExecution(t *testing.T) {
	reg := tool.NewRegistry()
	reg.Register(tool.WriteTool{})
	reg.Register(tool.EditTool{})
	if !tool.NeedsSerialExecution("write", nil, reg, nil) {
		t.Fatal("write should be serial")
	}
	if !tool.NeedsSerialExecution("Bash", nil, reg, nil) {
		t.Fatal("bash should be serial")
	}
	if !tool.NeedsSerialExecution("notebook", nil, reg, nil) {
		t.Fatal("notebook should be serial")
	}
	if tool.NeedsSerialExecution("read", nil, reg, nil) {
		t.Fatal("read should be parallel")
	}
}

func TestExtractLastAssistantText_SkipsReasoning(t *testing.T) {
	msgs := []*session.MessageWithParts{
		{
			Info: session.MessageInfo{Role: session.RoleAssistant},
			Parts: []session.Part{
				{Type: session.PartReasoning, Data: jsonReasoningPart("thinking only")},
			},
		},
	}
	if got := extractLastAssistantText(msgs); got != "" {
		t.Fatalf("L1 should not use reasoning, got %q", got)
	}
}

func TestExtractLastAssistantTextOpts_AllowsReasoning(t *testing.T) {
	msgs := []*session.MessageWithParts{
		{
			Info: session.MessageInfo{Role: session.RoleAssistant},
			Parts: []session.Part{
				{Type: session.PartReasoning, Data: jsonReasoningPart("search answer")},
			},
		},
	}
	if got := extractLastAssistantTextOpts(msgs, true); got != "search answer" {
		t.Fatalf("search synthesis may use reasoning fallback, got %q", got)
	}
}

func TestExtractLastAssistantText_PrefersTextOverReasoning(t *testing.T) {
	msgs := []*session.MessageWithParts{
		{
			Info: session.MessageInfo{Role: session.RoleAssistant},
			Parts: []session.Part{
				{Type: session.PartReasoning, Data: jsonReasoningPart("thinking")},
				{Type: session.PartText, Data: jsonTextPart("visible answer")},
			},
		},
	}
	if got := extractLastAssistantText(msgs); got != "visible answer" {
		t.Fatalf("text should win over reasoning, got %q", got)
	}
}

func TestShouldBreakRetriesStopWithOnlyReasoning(t *testing.T) {
	finish := "stop"
	msgs := []*session.MessageWithParts{
		{
			Info: session.MessageInfo{
				Role:   session.RoleAssistant,
				Finish: &finish,
			},
			Parts: []session.Part{
				{Type: session.PartReasoning, Data: jsonReasoningPart("Logo 需要先确认一下")},
			},
		},
	}
	got := shouldBreak(msgs)
	if got.shouldBreak {
		t.Fatal("stop with only reasoning must not break")
	}
	if !got.retryNeeded {
		t.Fatal("stop with only reasoning should retry")
	}
}

func TestShouldBreakStopsWhenAssistantHasText(t *testing.T) {
	finish := "stop"
	msgs := []*session.MessageWithParts{
		{
			Info: session.MessageInfo{
				Role:   session.RoleAssistant,
				Finish: &finish,
			},
			Parts: []session.Part{
				{Type: session.PartText, Data: jsonTextPart("已更新方案摘要")},
			},
		},
	}
	got := shouldBreak(msgs)
	if !got.shouldBreak || got.retryNeeded {
		t.Fatalf("stop with text should break cleanly, got %+v", got)
	}
}

func jsonReasoningPart(text string) []byte {
	b, _ := json.Marshal(session.ReasoningPartData{Text: text})
	return b
}

// --- P0/P1/P2 guardrail helper tests ---

func TestBuildToolCallsFingerprint_SingleTool(t *testing.T) {
	calls := []pendingToolCall{
		{Name: "read", Input: json.RawMessage(`{"path":"/foo"}`)},
	}
	fp := buildToolCallsFingerprint(calls)
	if fp == "" {
		t.Fatal("expected non-empty fingerprint")
	}
	// Same input should produce same fingerprint.
	fp2 := buildToolCallsFingerprint(calls)
	if fp != fp2 {
		t.Fatalf("fingerprint not stable: %q vs %q", fp, fp2)
	}
}

func TestBuildToolCallsFingerprint_DifferentInputs(t *testing.T) {
	calls1 := []pendingToolCall{
		{Name: "read", Input: json.RawMessage(`{"path":"/foo"}`)},
	}
	calls2 := []pendingToolCall{
		{Name: "read", Input: json.RawMessage(`{"path":"/bar"}`)},
	}
	fp1 := buildToolCallsFingerprint(calls1)
	fp2 := buildToolCallsFingerprint(calls2)
	if fp1 == fp2 {
		t.Fatalf("different inputs should produce different fingerprints: %q", fp1)
	}
}

func TestBuildToolCallsFingerprint_MultipleTools(t *testing.T) {
	calls := []pendingToolCall{
		{Name: "read", Input: json.RawMessage(`{"path":"/a"}`)},
		{Name: "grep", Input: json.RawMessage(`{"pattern":"foo"}`)},
	}
	fp := buildToolCallsFingerprint(calls)
	if fp == "" {
		t.Fatal("expected non-empty fingerprint for multi-tool calls")
	}
}

func TestDedupStrings(t *testing.T) {
	in := []string{"bash", "read", "bash", "grep", "read"}
	got := dedupStrings(in)
	want := []string{"bash", "read", "grep"}
	if len(got) != len(want) {
		t.Fatalf("dedupStrings: got %v, want %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("dedupStrings[%d]: got %q, want %q", i, got[i], want[i])
		}
	}
}

func TestDedupStrings_Empty(t *testing.T) {
	got := dedupStrings(nil)
	if len(got) != 0 {
		t.Fatalf("dedupStrings(nil) = %v, want []", got)
	}
}

func TestMustMarshalJSON(t *testing.T) {
	data := mustMarshalJSON(session.TextPartData{Text: "hello"})
	var out session.TextPartData
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("mustMarshalJSON produced invalid JSON: %v", err)
	}
	if out.Text != "hello" {
		t.Fatalf("mustMarshalJSON roundtrip: got %q, want %q", out.Text, "hello")
	}
}

func TestToolDataStateTime_NilPart(t *testing.T) {
	got := toolDataStateTime(nil)
	if got.Start != 0 || got.End != 0 {
		t.Fatalf("nil part should return zero time, got %+v", got)
	}
}

func TestToolGuardConstants(t *testing.T) {
	// Verify guard constants are sane positive values.
	if MaxConsecutiveToolCalls <= 0 {
		t.Errorf("MaxConsecutiveToolCalls = %d, want > 0", MaxConsecutiveToolCalls)
	}
	if MaxToolConsecutiveFailures <= 0 {
		t.Errorf("MaxToolConsecutiveFailures = %d, want > 0", MaxToolConsecutiveFailures)
	}
	if MaxToolCallsPerResponse <= 0 {
		t.Errorf("MaxToolCallsPerResponse = %d, want > 0", MaxToolCallsPerResponse)
	}
}

// TestToolCallAdmission_NoContentDedup guards against regressing the P3 gate
// back into content-based rejection. EventToolCallStart fires before
// EventToolCallDelta has streamed a call's arguments in, so at admission time
// every call's input looks empty regardless of what it will end up being.
// Rejecting a second same-named call for "looking like a duplicate" at that
// point drops legitimate calls (e.g. two distinct bash commands in one
// turn): the model never receives a result, retries, and the per-tool
// failure counter (P2) eventually disables the tool. Real duplicate-argument
// detection must stay downstream (P1), once the input has fully accumulated.
func TestToolCallAdmission_NoContentDedup(t *testing.T) {
	gate := newToolCallAdmission(MaxToolCallsPerResponse)

	for i := 0; i < 5; i++ {
		if ok, reason := gate.allow(); !ok {
			t.Fatalf("call %d should be admitted regardless of (unseen) argument content, got reason %q", i, reason)
		}
	}
}

func TestToolCallAdmission_PerResponseCap(t *testing.T) {
	gate := newToolCallAdmission(3)
	for i := 0; i < 3; i++ {
		if ok, _ := gate.allow(); !ok {
			t.Fatalf("call %d should be admitted", i)
		}
	}
	// 4th call exceeds the per-response cap.
	if ok, _ := gate.allow(); ok {
		t.Fatal("4th call should be dropped by per-response cap")
	}
}

func TestShouldBreakMarksLengthTruncatedWithPartialOutput(t *testing.T) {
	finish := "length"
	msgs := []*session.MessageWithParts{
		{
			Info: session.MessageInfo{
				Role:   session.RoleAssistant,
				Finish: &finish,
			},
			Parts: []session.Part{
				{Type: session.PartText, Data: jsonTextPart("写到一半被输出预算截断的回")},
			},
		},
	}
	got := shouldBreak(msgs)
	if !got.shouldBreak {
		t.Fatal("length with partial output should break (the loop layer decides whether to auto-retry)")
	}
	if got.retryNeeded {
		t.Fatal("length with partial output is not a thinking-only overflow, must not use the thinking retry path")
	}
	if !got.truncated {
		t.Fatal("length with partial output must be marked truncated so the loop can re-issue with a larger budget")
	}
}

func TestShouldBreakStopWithOutputIsNotTruncated(t *testing.T) {
	finish := "stop"
	msgs := []*session.MessageWithParts{
		{
			Info: session.MessageInfo{
				Role:   session.RoleAssistant,
				Finish: &finish,
			},
			Parts: []session.Part{
				{Type: session.PartText, Data: jsonTextPart("正常完成的回答")},
			},
		},
	}
	got := shouldBreak(msgs)
	if !got.shouldBreak || got.retryNeeded || got.truncated {
		t.Fatalf("stop with text must break cleanly without retry/truncation flags, got %+v", got)
	}
}
