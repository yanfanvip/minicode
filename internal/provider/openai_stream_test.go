package provider

import (
	"io"
	"strings"
	"testing"
)

func TestStreamEventsDeduplicatesRepeatedToolCallID(t *testing.T) {
	sse := strings.Join([]string{
		`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"doc_retrieve","arguments":"{\"query\":\"q\"}"}}]}}]}`,
		`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"arguments":"{}"}}]}}]}`,
		`data: {"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
		`data: [DONE]`,
		``,
	}, "\n")

	p := &OpenAIProvider{}
	ch := make(chan StreamEvent, 16)
	go p.streamEvents(io.NopCloser(strings.NewReader(sse)), ch)

	var starts, deltas, finishes int
	for evt := range ch {
		switch evt.Type {
		case EventToolCallStart:
			starts++
			if evt.ToolCallID != "call_1" {
				t.Fatalf("unexpected tool call id: %q", evt.ToolCallID)
			}
		case EventToolCallDelta:
			deltas++
			if evt.ToolCallID != "call_1" {
				t.Fatalf("unexpected tool delta id: %q", evt.ToolCallID)
			}
		case EventFinish:
			finishes++
		}
	}

	if starts != 1 {
		t.Fatalf("EventToolCallStart count = %d, want 1", starts)
	}
	if deltas != 0 {
		t.Fatalf("EventToolCallDelta count = %d, want 0 for repeated-id start chunk", deltas)
	}
	if finishes != 1 {
		t.Fatalf("EventFinish count = %d, want 1", finishes)
	}
}

// TestStreamEventsHandlesToolCallWithoutAnyID reproduces an OpenAI-compatible
// provider that never sends a tool_call "id" field, not even on the call's
// first chunk (observed with some MiMo-compatible gateways). Before the fix,
// this index was only ever registered in activeToolCalls by the tc.ID != ""
// branch, so an id-less first chunk fell straight to `tc.ID = activeToolCalls[index]`
// (empty), then hit the `if tc.ID == "" { continue }` bailout — silently
// discarding the call's name and every argument chunk. The model then saw no
// result at all for its tool call, not even an error, and would retry.
func TestStreamEventsHandlesToolCallWithoutAnyID(t *testing.T) {
	sse := strings.Join([]string{
		`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"name":"bash","arguments":"{\"cmd\""}}]}}]}`,
		`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":":\"ls\"}"}}]}}]}`,
		`data: {"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
		`data: [DONE]`,
		``,
	}, "\n")

	p := &OpenAIProvider{}
	ch := make(chan StreamEvent, 16)
	go p.streamEvents(io.NopCloser(strings.NewReader(sse)), ch)

	var start *StreamEvent
	var deltas []StreamEvent
	for evt := range ch {
		e := evt
		switch e.Type {
		case EventToolCallStart:
			start = &e
		case EventToolCallDelta:
			deltas = append(deltas, e)
		}
	}

	if start == nil {
		t.Fatal("expected an EventToolCallStart even though the provider never sent an id")
	}
	if start.ToolName != "bash" {
		t.Fatalf("tool name = %q, want %q", start.ToolName, "bash")
	}
	if start.ToolCallID == "" {
		t.Fatal("expected a synthesized non-empty ToolCallID")
	}

	args := string(start.ToolInput)
	for _, d := range deltas {
		if d.ToolCallID != start.ToolCallID {
			t.Fatalf("delta id %q does not match start id %q — deltas were dropped", d.ToolCallID, start.ToolCallID)
		}
		args += string(d.ToolInput)
	}
	if want := `{"cmd":"ls"}`; args != want {
		t.Fatalf("accumulated arguments = %q, want %q", args, want)
	}
}
