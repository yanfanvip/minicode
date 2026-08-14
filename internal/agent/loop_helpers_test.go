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
	if !tool.NeedsSerialExecution("save_insight", nil, reg, nil) {
		t.Fatal("save_insight should be serial")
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
