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

// TestStreamEventsAcceptsDataWithoutSpace 复现 newegg 等兼容网关的流式格式：
// SSE 数据行写作 `data:{...}`（`data:` 后无空格）。旧解析器用 `bytes.HasPrefix(line, "data: ")`
// 强制要求空格，导致这些 chunk 被整行跳过、正文全部丢失，最后由流尾兜底
// emitFinish("stop") 让消息"完成但零内容"，前端据此显示"无回复"。
func TestStreamEventsAcceptsDataWithoutSpace(t *testing.T) {
	sse := strings.Join([]string{
		`data:{"choices":[{"index":0,"delta":{"role":"model","content":"Hello"}}]}`,
		`data:{"choices":[{"index":0,"delta":{"role":"model","content":" world"}}]}`,
		`data:{"choices":[{"index":0,"delta":{"role":"model"},"finish_reason":"stop"}],"usage":{"completion_tokens":2,"prompt_tokens":1,"total_tokens":3}}`,
		`data:[DONE]`,
		``,
	}, "\n")

	p := &OpenAIProvider{}
	ch := make(chan StreamEvent, 16)
	go p.streamEvents(io.NopCloser(strings.NewReader(sse)), ch)

	var text strings.Builder
	var finishes int
	for evt := range ch {
		switch evt.Type {
		case EventTextDelta:
			text.WriteString(evt.Text)
		case EventFinish:
			finishes++
		}
	}

	if got := text.String(); got != "Hello world" {
		t.Fatalf("text = %q, want %q", got, "Hello world")
	}
	if finishes != 1 {
		t.Fatalf("EventFinish count = %d, want 1", finishes)
	}
}

// TestStreamEventsNoParseableSSEEmitsError 覆盖"响应不是 SSE（JSON 错误体/HTML
// 网关页）或全部 data chunk 解析失败"的场景。旧逻辑在流尾无条件 emitFinish("stop")，
// 把零内容伪装成正常完成，agent 层落库 finish="stop" 零 parts，前端显示「无回复」
// 且无错误可重试。现在必须上报 EventError。
func TestStreamEventsNoParseableSSEEmitsError(t *testing.T) {
	cases := map[string]string{
		"json_error_body": `{"error":{"message":"upstream unavailable","code":503}}`,
		"all_chunks_bad":  "data: {not-json\n",
	}
	for name, sse := range cases {
		t.Run(name, func(t *testing.T) {
			p := &OpenAIProvider{id: "test"}
			ch := make(chan StreamEvent, 16)
			go p.streamEvents(io.NopCloser(strings.NewReader(sse)), ch)

			var gotErr string
			var finishes int
			for evt := range ch {
				switch evt.Type {
				case EventError:
					gotErr = evt.Error
				case EventFinish:
					finishes++
				}
			}
			if gotErr == "" {
				t.Fatal("expected EventError for a stream with no parseable SSE events, got none (would surface as 无回复)")
			}
			if finishes != 0 {
				t.Fatalf("EventFinish count = %d, want 0 — must not fake a normal completion", finishes)
			}
		})
	}
}
