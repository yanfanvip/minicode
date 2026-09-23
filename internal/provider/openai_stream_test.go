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
