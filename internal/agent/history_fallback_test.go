package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/provider"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

func makeHistoryMessages() []*session.MessageWithParts {
	toolData := func(callID, toolName string) json.RawMessage {
		b, _ := json.Marshal(session.ToolPartData{Tool: toolName, CallID: callID, State: session.ToolState{Status: session.ToolCompleted}})
		return b
	}

	return []*session.MessageWithParts{
		// 0: user "question 1"
		{Info: session.MessageInfo{ID: "m0", Role: session.RoleUser}, Parts: []session.Part{{Type: session.PartText, Data: textJSON("question 1")}}},
		// 1: assistant answer
		{Info: session.MessageInfo{ID: "m1", Role: session.RoleAssistant}, Parts: []session.Part{{Type: session.PartText, Data: textJSON("answer 1")}}},
		// 2: user "question 2"
		{Info: session.MessageInfo{ID: "m2", Role: session.RoleUser}, Parts: []session.Part{{Type: session.PartText, Data: textJSON("question 2")}}},
		// 3: assistant tool call
		{Info: session.MessageInfo{ID: "m3", Role: session.RoleAssistant}, Parts: []session.Part{{Type: session.PartTool, Data: toolData("t1", "read")}}},
		// 4: user tool result
		{Info: session.MessageInfo{ID: "m4", Role: session.RoleUser}, Parts: []session.Part{{Type: session.PartTool, Data: toolData("t1", "read")}}},
		// 5: assistant answer 2
		{Info: session.MessageInfo{ID: "m5", Role: session.RoleAssistant}, Parts: []session.Part{{Type: session.PartText, Data: textJSON("answer 2")}}},
		// 6: user "question 3" (current turn)
		{Info: session.MessageInfo{ID: "m6", Role: session.RoleUser}, Parts: []session.Part{{Type: session.PartText, Data: textJSON("question 3")}}},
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
	// Single turn — no previous history
	msgs := []*session.MessageWithParts{
		{Info: session.MessageInfo{ID: "m0", Role: session.RoleUser}, Parts: []session.Part{{Type: session.PartText, Data: textJSON("hello")}}},
	}
	result := prependFallbackHistory(msgs, 0, "")
	if len(result) != 1 {
		t.Fatalf("expected 1 message, got %d", len(result))
	}
}

func TestIsTurnStartUserMessage_FileOnly(t *testing.T) {
	fileData, _ := json.Marshal(session.FilePartData{})
	fileMsg := &session.MessageWithParts{
		Info:  session.MessageInfo{ID: "f1", Role: session.RoleUser},
		Parts: []session.Part{{Type: session.PartFile, Data: fileData}},
	}
	if !isTurnStartUserMessage(fileMsg) {
		t.Fatal("file-only user prompt must count as a turn start")
	}
	toolResultData, _ := json.Marshal(session.ToolPartData{Tool: "read", CallID: "t1", State: session.ToolState{Status: session.ToolCompleted}})
	toolResultMsg := &session.MessageWithParts{
		Info:  session.MessageInfo{ID: "t1", Role: session.RoleUser},
		Parts: []session.Part{{Type: session.PartTool, Data: toolResultData}},
	}
	if isTurnStartUserMessage(toolResultMsg) {
		t.Fatal("tool-result user message must not count as a turn start")
	}
}

func TestFallbackTailTurns_RecentTurnsOnly(t *testing.T) {
	msgs := makeHistoryMessages() // user turns at 0, 2, 6
	if got := fallbackTailTurns(msgs, 3); got != 0 {
		t.Fatalf("expected 0 (all 3 turns), got %d", got)
	}
	if got := fallbackTailTurns(msgs, 2); got != 2 {
		t.Fatalf("expected 2 (last 2 turns), got %d", got)
	}
	if got := fallbackTailTurns(msgs, 1); got != 6 {
		t.Fatalf("expected 6 (last turn), got %d", got)
	}
}

func TestFallbackTailTurns_NoUserTurns(t *testing.T) {
	msgs := []*session.MessageWithParts{
		{Info: session.MessageInfo{ID: "m0", Role: session.RoleAssistant}, Parts: []session.Part{{Type: session.PartText, Data: textJSON("orphan")}}},
	}
	if got := fallbackTailTurns(msgs, 3); got != 0 {
		t.Fatalf("expected 0 fallback for a session without user turns, got %d", got)
	}
}

// toolData / textData are fixture aliases for part payloads (see toolPartJSON
// / textJSON in turn_start_test.go).
func toolData(callID, toolName string) json.RawMessage {
	return toolPartJSON(callID, toolName)
}

func textData(text string) json.RawMessage {
	return textJSON(text)
}

// fakeStreamProvider is a minimal provider.Provider for summarization tests.
type fakeStreamProvider struct {
	response string
	err      error
	calls    int
}

func (f *fakeStreamProvider) ID() string                   { return "fake" }
func (f *fakeStreamProvider) Models() []provider.ModelInfo { return nil }
func (f *fakeStreamProvider) StreamChat(ctx context.Context, req provider.StreamRequest) (<-chan provider.StreamEvent, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	ch := make(chan provider.StreamEvent, 2)
	ch <- provider.StreamEvent{Type: provider.EventTextDelta, Text: f.response}
	close(ch)
	return ch, nil
}

func fallbackTestProfile() *ModelContextProfile {
	return &ModelContextProfile{ContextWindowTokens: 128000, SoftLimitTokens: 60000, MaxSummaryChars: 20000}
}

func TestSummarizeFallbackHistory_SmallHistoryStaysVerbatim(t *testing.T) {
	msgs := makeHistoryMessages()
	p := &fakeStreamProvider{response: "摘要"}
	lr := &LoopRunner{}
	sum, ok := lr.summarizeFallbackHistory(context.Background(), p, "m", fallbackTestProfile(), "sys", nil, msgs, 6, summaryItemRef{})
	if ok || sum != "" {
		t.Fatalf("small history must stay verbatim, got ok=%v sum=%q", ok, sum)
	}
	if p.calls != 0 {
		t.Fatalf("no LLM call expected for small history, got %d", p.calls)
	}
}

func TestSummarizeFallbackHistory_LargeHistorySummarized(t *testing.T) {
	big := strings.Repeat("x", 10000) // ≈2500 tokens > threshold
	msgs := []*session.MessageWithParts{
		{Info: session.MessageInfo{ID: "m0", Role: session.RoleUser}, Parts: []session.Part{{Type: session.PartText, Data: textJSON("q1")}}},
		{Info: session.MessageInfo{ID: "m1", Role: session.RoleAssistant}, Parts: []session.Part{{Type: session.PartText, Data: textJSON(big)}}},
		{Info: session.MessageInfo{ID: "m2", Role: session.RoleUser}, Parts: []session.Part{{Type: session.PartText, Data: textJSON("q2")}}},
	}
	p := &fakeStreamProvider{response: "## 历史摘要内容"}
	lr := &LoopRunner{}
	sum, ok := lr.summarizeFallbackHistory(context.Background(), p, "m", fallbackTestProfile(), "sys", nil, msgs, 2, summaryItemRef{})
	if !ok || sum != "## 历史摘要内容" {
		t.Fatalf("large history must be summarized, got ok=%v sum=%q", ok, sum)
	}
	if p.calls != 1 {
		t.Fatalf("expected 1 summarizer call, got %d", p.calls)
	}
}

func TestSummarizeFallbackHistory_LLMFailureFallsBack(t *testing.T) {
	big := strings.Repeat("x", 10000)
	msgs := []*session.MessageWithParts{
		{Info: session.MessageInfo{ID: "m0", Role: session.RoleUser}, Parts: []session.Part{{Type: session.PartText, Data: textJSON("q1")}}},
		{Info: session.MessageInfo{ID: "m1", Role: session.RoleAssistant}, Parts: []session.Part{{Type: session.PartText, Data: textJSON(big)}}},
		{Info: session.MessageInfo{ID: "m2", Role: session.RoleUser}, Parts: []session.Part{{Type: session.PartText, Data: textJSON("q2")}}},
	}
	p := &fakeStreamProvider{err: errors.New("provider down")}
	lr := &LoopRunner{}
	sum, ok := lr.summarizeFallbackHistory(context.Background(), p, "m", fallbackTestProfile(), "sys", nil, msgs, 2, summaryItemRef{})
	if ok || sum != "" {
		t.Fatalf("summarizer failure must fall back to verbatim history, got ok=%v sum=%q", ok, sum)
	}
}
