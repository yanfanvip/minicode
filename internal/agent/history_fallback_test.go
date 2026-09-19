package agent

import (
	"encoding/json"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/session"
)

func makeHistoryMessages() []*session.MessageWithParts {
	textData := func(text string) json.RawMessage {
		b, _ := json.Marshal(session.TextPartData{Text: text})
		return b
	}
	toolData := func(callID, toolName string) json.RawMessage {
		b, _ := json.Marshal(session.ToolPartData{Tool: toolName, CallID: callID, State: session.ToolState{Status: session.ToolCompleted}})
		return b
	}

	return []*session.MessageWithParts{
		// 0: user "question 1"
		{Info: session.MessageInfo{ID: "m0", Role: session.RoleUser}, Parts: []session.Part{{Type: session.PartText, Data: textData("question 1")}}},
		// 1: assistant answer
		{Info: session.MessageInfo{ID: "m1", Role: session.RoleAssistant}, Parts: []session.Part{{Type: session.PartText, Data: textData("answer 1")}}},
		// 2: user "question 2"
		{Info: session.MessageInfo{ID: "m2", Role: session.RoleUser}, Parts: []session.Part{{Type: session.PartText, Data: textData("question 2")}}},
		// 3: assistant tool call
		{Info: session.MessageInfo{ID: "m3", Role: session.RoleAssistant}, Parts: []session.Part{{Type: session.PartTool, Data: toolData("t1", "read")}}},
		// 4: user tool result
		{Info: session.MessageInfo{ID: "m4", Role: session.RoleUser}, Parts: []session.Part{{Type: session.PartTool, Data: toolData("t1", "read")}}},
		// 5: assistant answer 2
		{Info: session.MessageInfo{ID: "m5", Role: session.RoleAssistant}, Parts: []session.Part{{Type: session.PartText, Data: textData("answer 2")}}},
		// 6: user "question 3" (current turn)
		{Info: session.MessageInfo{ID: "m6", Role: session.RoleUser}, Parts: []session.Part{{Type: session.PartText, Data: textData("question 3")}}},
	}
}

func TestFindPreviousTurnStarts(t *testing.T) {
	msgs := makeHistoryMessages()
	// turnStartIdx = 6 (question 3), should find question 2 (2) and question 1 (0)
	starts := findPreviousTurnStarts(msgs, 6, 3)
	if len(starts) != 2 {
		t.Fatalf("expected 2 turn starts, got %d: %v", len(starts), starts)
	}
	if starts[0] != 0 || starts[1] != 2 {
		t.Fatalf("expected [0, 2], got %v", starts)
	}
}

func TestFindPreviousTurnStarts_MaxTurns(t *testing.T) {
	msgs := makeHistoryMessages()
	starts := findPreviousTurnStarts(msgs, 6, 1)
	if len(starts) != 1 {
		t.Fatalf("expected 1 turn start, got %d", len(starts))
	}
	if starts[0] != 2 {
		t.Fatalf("expected [2], got %v", starts)
	}
}

func TestPrependFallbackHistory_EmptyL1(t *testing.T) {
	msgs := makeHistoryMessages()
	result := prependFallbackHistory(msgs, 6, "")
	// Should include turn 0 (question1), turn 1 (answer1), turn 2-5 (turn2 full), turn 6 (question3)
	if len(result) < 7 {
		t.Fatalf("expected at least 7 messages, got %d", len(result))
	}
	// First message should be the earliest previous turn
	if result[0].Info.ID != "m0" {
		t.Fatalf("first message should be m0, got %s", result[0].Info.ID)
	}
	// Last should be current turn
	if result[len(result)-1].Info.ID != "m6" {
		t.Fatalf("last message should be m6, got %s", result[len(result)-1].Info.ID)
	}
}

func TestPrependFallbackHistory_NonEmptyL1(t *testing.T) {
	msgs := makeHistoryMessages()
	// When L1 is not empty, should NOT prepend history — just send current turn.
	result := prependFallbackHistory(msgs, 6, "some summary")
	if len(result) != 1 {
		t.Fatalf("expected 1 message (current turn only), got %d", len(result))
	}
	if result[0].Info.ID != "m6" {
		t.Fatalf("expected m6, got %s", result[0].Info.ID)
	}
}

func TestPrependFallbackHistory_NoPreviousTurns(t *testing.T) {
	textData := func(text string) json.RawMessage {
		b, _ := json.Marshal(session.TextPartData{Text: text})
		return b
	}
	// Single turn — no previous history
	msgs := []*session.MessageWithParts{
		{Info: session.MessageInfo{ID: "m0", Role: session.RoleUser}, Parts: []session.Part{{Type: session.PartText, Data: textData("hello")}}},
	}
	result := prependFallbackHistory(msgs, 0, "")
	if len(result) != 1 {
		t.Fatalf("expected 1 message, got %d", len(result))
	}
}
