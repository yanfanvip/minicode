package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/session"
)

// makeSteeringHistory builds a turn with a mid-run injected steering prompt:
//
//	0: user task "修 bug"
//	1: assistant tool call (finish=tool_calls)
//	2: user tool result
//	3: user steering "顺便加个测试"  ← queue "send now" injection
func makeSteeringHistory() []*session.MessageWithParts {
	textData := func(text string) json.RawMessage {
		b, _ := json.Marshal(session.TextPartData{Text: text})
		return b
	}
	toolData := func(callID, toolName string) json.RawMessage {
		b, _ := json.Marshal(session.ToolPartData{Tool: toolName, CallID: callID, State: session.ToolState{Status: session.ToolCompleted}})
		return b
	}
	toolCalls := "tool_calls"
	return []*session.MessageWithParts{
		{Info: session.MessageInfo{ID: "m0", Role: session.RoleUser}, Parts: []session.Part{{Type: session.PartText, Data: textData("修 bug")}}},
		{Info: session.MessageInfo{ID: "m1", Role: session.RoleAssistant, Finish: &toolCalls}, Parts: []session.Part{{Type: session.PartTool, Data: toolData("t1", "read")}}},
		{Info: session.MessageInfo{ID: "m2", Role: session.RoleUser}, Parts: []session.Part{{Type: session.PartTool, Data: toolData("t1", "read")}}},
		{Info: session.MessageInfo{ID: "m3", Role: session.RoleUser}, Parts: []session.Part{{Type: session.PartText, Data: textData("顺便加个测试")}}},
	}
}

func TestFindTurnStartIndex_PlainTurn(t *testing.T) {
	msgs := makeSteeringHistory()[:3] // without the steering message
	if got := findTurnStartIndex(msgs); got != 0 {
		t.Fatalf("expected turn start 0, got %d", got)
	}
}

func TestFindTurnStartIndex_InjectedSteeringDoesNotResetTurn(t *testing.T) {
	msgs := makeSteeringHistory()
	// The steering message (index 3) is part of the same turn — the turn must
	// still start at the original task (index 0) so the model keeps the context.
	if got := findTurnStartIndex(msgs); got != 0 {
		t.Fatalf("expected turn start 0 (task), got %d", got)
	}
}

func TestFindTurnStartIndex_AfterCompletedTurn(t *testing.T) {
	textData := func(text string) json.RawMessage {
		b, _ := json.Marshal(session.TextPartData{Text: text})
		return b
	}
	stop := "stop"
	msgs := []*session.MessageWithParts{
		{Info: session.MessageInfo{ID: "m0", Role: session.RoleUser}, Parts: []session.Part{{Type: session.PartText, Data: textData("q1")}}},
		{Info: session.MessageInfo{ID: "m1", Role: session.RoleAssistant, Finish: &stop}, Parts: []session.Part{{Type: session.PartText, Data: textData("a1")}}},
		{Info: session.MessageInfo{ID: "m2", Role: session.RoleUser}, Parts: []session.Part{{Type: session.PartText, Data: textData("q2")}}},
	}
	if got := findTurnStartIndex(msgs); got != 2 {
		t.Fatalf("expected turn start 2, got %d", got)
	}
}

func TestFindTurnStartIndex_AfterErrorTurnWithToolParts(t *testing.T) {
	textData := func(text string) json.RawMessage {
		b, _ := json.Marshal(session.TextPartData{Text: text})
		return b
	}
	toolData, _ := json.Marshal(session.ToolPartData{Tool: "read", CallID: "t1", State: session.ToolState{Status: session.ToolError}})
	errFinish := "error"
	msgs := []*session.MessageWithParts{
		{Info: session.MessageInfo{ID: "m0", Role: session.RoleUser}, Parts: []session.Part{{Type: session.PartText, Data: textData("q1")}}},
		// error ends the turn even though tool calls were emitted
		{Info: session.MessageInfo{ID: "m1", Role: session.RoleAssistant, Finish: &errFinish}, Parts: []session.Part{{Type: session.PartTool, Data: toolData}}},
		{Info: session.MessageInfo{ID: "m2", Role: session.RoleUser}, Parts: []session.Part{{Type: session.PartText, Data: textData("q2")}}},
	}
	if got := findTurnStartIndex(msgs); got != 2 {
		t.Fatalf("expected turn start 2, got %d", got)
	}
}

func TestFindCompletedTurnStartIndex_SpansSteeringPrompt(t *testing.T) {
	msgs := makeSteeringHistory()
	stop := "stop"
	msgs = append(msgs, &session.MessageWithParts{
		Info: session.MessageInfo{ID: "m4", Role: session.RoleAssistant, Finish: &stop},
		Parts: []session.Part{{
			Type: session.PartText,
			Data: textJSON("done"),
		}},
	})
	// The completed turn covers task + steering; its start is the task (0).
	if got := findCompletedTurnStartIndex(msgs); got != 0 {
		t.Fatalf("expected completed turn start 0, got %d", got)
	}
}

func TestFindCompletedTurnStartIndex_SecondTurn(t *testing.T) {
	msgs := makeSteeringHistory()
	stop := "stop"
	msgs = append(msgs,
		&session.MessageWithParts{
			Info:  session.MessageInfo{ID: "m4", Role: session.RoleAssistant, Finish: &stop},
			Parts: []session.Part{{Type: session.PartText, Data: textJSON("done")}},
		},
		&session.MessageWithParts{
			Info:  session.MessageInfo{ID: "m5", Role: session.RoleUser},
			Parts: []session.Part{{Type: session.PartText, Data: textJSON("q2")}},
		},
		&session.MessageWithParts{
			Info:  session.MessageInfo{ID: "m6", Role: session.RoleAssistant, Finish: &stop},
			Parts: []session.Part{{Type: session.PartText, Data: textJSON("a2")}},
		},
	)
	if got := findCompletedTurnStartIndex(msgs); got != 5 {
		t.Fatalf("expected completed turn start 5, got %d", got)
	}
}

func TestToProviderMessages_MemoryModeKeepsSteeringTurnIntact(t *testing.T) {
	msgs := makeSteeringHistory()
	turnStart := findTurnStartIndex(msgs)
	if turnStart != 0 {
		t.Fatalf("expected turn start 0, got %d", turnStart)
	}
	out := toProviderMessages(msgs, true, msgs, turnStart, messageConvertOpts{})
	var joined strings.Builder
	for _, m := range out {
		var s string
		_ = json.Unmarshal(m.Content, &s)
		joined.WriteString(s)
		joined.WriteString("\n")
	}
	text := joined.String()
	if !strings.Contains(text, "修 bug") {
		t.Fatalf("model messages lost the original task: %q", text)
	}
	if !strings.Contains(text, "顺便加个测试") {
		t.Fatalf("model messages lost the injected steering prompt: %q", text)
	}
	// Tool call + result pairing must survive as well.
	hasToolCall := false
	hasToolResult := false
	for _, m := range out {
		if m.Role == "assistant" && len(m.ToolCalls) > 0 {
			hasToolCall = true
		}
		if m.Role == "tool" && m.ToolCallID == "t1" {
			hasToolResult = true
		}
	}
	if !hasToolCall || !hasToolResult {
		t.Fatalf("tool call/result pairing lost: call=%v result=%v", hasToolCall, hasToolResult)
	}
}

// textJSON marshals a text part payload for test fixtures.
func textJSON(text string) json.RawMessage {
	b, _ := json.Marshal(session.TextPartData{Text: text})
	return b
}

// toolPartJSON marshals a tool part payload for test fixtures.
func toolPartJSON(callID, toolName string) json.RawMessage {
	b, _ := json.Marshal(session.ToolPartData{Tool: toolName, CallID: callID, State: session.ToolState{Status: session.ToolCompleted}})
	return b
}

func TestFindTurnStartIndex_AttachmentOnlyPromptWithInFlightTool(t *testing.T) {
	// A file-only user prompt (no text part) must still be recognized as a
	// turn start, and the in-flight tool call at the tail must not be treated
	// as an abandoned chain.
	stop := "stop"
	toolCalls := "tool_calls"
	fileData, _ := json.Marshal(session.FilePartData{})
	msgs := []*session.MessageWithParts{
		{Info: session.MessageInfo{ID: "m0", Role: session.RoleUser}, Parts: []session.Part{{Type: session.PartText, Data: textJSON("q1")}}},
		{Info: session.MessageInfo{ID: "m1", Role: session.RoleAssistant, Finish: &stop}, Parts: []session.Part{{Type: session.PartText, Data: textJSON("a1")}}},
		{Info: session.MessageInfo{ID: "m2", Role: session.RoleUser}, Parts: []session.Part{{Type: session.PartFile, Data: fileData}}},
		{Info: session.MessageInfo{ID: "m3", Role: session.RoleAssistant, Finish: &toolCalls}, Parts: []session.Part{{Type: session.PartTool, Data: toolPartJSON("t1", "read")}}},
	}
	if got := findTurnStartIndex(msgs); got != 2 {
		t.Fatalf("expected turn start 2 (attachment prompt), got %d", got)
	}
}

func TestFindTurnStartIndex_AbandonedToolChainResetsTurn(t *testing.T) {
	// q2's tool chain was abandoned (no tool result ever arrived) and the user
	// asked q3 afterwards. The new question starts the turn instead of dragging
	// the dead task along.
	stop := "stop"
	toolCalls := "tool_calls"
	msgs := []*session.MessageWithParts{
		{Info: session.MessageInfo{ID: "m0", Role: session.RoleUser}, Parts: []session.Part{{Type: session.PartText, Data: textJSON("q1")}}},
		{Info: session.MessageInfo{ID: "m1", Role: session.RoleAssistant, Finish: &stop}, Parts: []session.Part{{Type: session.PartText, Data: textJSON("a1")}}},
		{Info: session.MessageInfo{ID: "m2", Role: session.RoleUser}, Parts: []session.Part{{Type: session.PartText, Data: textJSON("q2")}}},
		{Info: session.MessageInfo{ID: "m3", Role: session.RoleAssistant, Finish: &toolCalls}, Parts: []session.Part{{Type: session.PartTool, Data: toolPartJSON("t1", "read")}}},
		// tool result for t1 is missing — chain abandoned
		{Info: session.MessageInfo{ID: "m4", Role: session.RoleUser}, Parts: []session.Part{{Type: session.PartText, Data: textJSON("q3")}}},
	}
	if got := findTurnStartIndex(msgs); got != 4 {
		t.Fatalf("expected turn start 4 (new question), got %d", got)
	}
}

func TestFindTurnStartIndex_CompletedToolChainNotDangling(t *testing.T) {
	// A completed tool chain mid-turn must not reset the turn start.
	msgs := makeSteeringHistory()
	if got := findTurnStartIndex(msgs); got != 0 {
		t.Fatalf("expected turn start 0, got %d", got)
	}
}
