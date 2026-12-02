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

// TestStreamEventsTruncatedStreamEmitsError 覆盖"流被中途掐断"的场景：已收到
// 部分内容，但既没有 [DONE] 终止符也没有 finish_reason 就 EOF（网关超时掐流、
// 服务端重启等优雅关闭）。旧逻辑在流尾兜底 emitFinish("stop")，把断流伪装成
// 正常完成，短路 agent 层的 stream-interrupted 检测，界面表现为「输出到一半
// 就静默停止」。现在必须上报可重试的 EventError。
func TestStreamEventsTruncatedStreamEmitsError(t *testing.T) {
	sse := strings.Join([]string{
		`data: {"choices":[{"index":0,"delta":{"role":"model","content":"Hello"}}]}`,
		`data: {"choices":[{"index":0,"delta":{"role":"model","content":" world, this reply was cut mid-"}}]}`,
		``, // no [DONE], no finish_reason — connection closed mid-response
	}, "\n")

	p := &OpenAIProvider{id: "test"}
	ch := make(chan StreamEvent, 16)
	go p.streamEvents(io.NopCloser(strings.NewReader(sse)), ch)

	var gotErr string
	var finishes int
	var text strings.Builder
	for evt := range ch {
		switch evt.Type {
		case EventError:
			gotErr = evt.Error
		case EventFinish:
			finishes++
		case EventTextDelta:
			text.WriteString(evt.Text)
		}
	}
	if text.String() == "" {
		t.Fatal("expected partial text to be delivered before the error")
	}
	if gotErr == "" {
		t.Fatal("expected EventError for a stream truncated before [DONE]/finish_reason, got none (would silently fake a normal stop)")
	}
	if !strings.Contains(gotErr, "stream truncated") {
		t.Fatalf("error = %q, want it to mention stream truncated", gotErr)
	}
	if finishes != 0 {
		t.Fatalf("EventFinish count = %d, want 0 — a truncated stream must not emit a normal finish", finishes)
	}
}

// TestStreamEventsDoneWithoutFinishReasonEmitsStop 保留既有兼容行为：部分
// provider 发送 [DONE] 终止符但省略 finish_reason，这仍是正常结束，应兜底
// emitFinish("stop") 而不是报错。
func TestStreamEventsDoneWithoutFinishReasonEmitsStop(t *testing.T) {
	sse := strings.Join([]string{
		`data: {"choices":[{"index":0,"delta":{"role":"model","content":"done here"}}]}`,
		`data: [DONE]`,
		``,
	}, "\n")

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
	if gotErr != "" {
		t.Fatalf("unexpected EventError %q — [DONE] without finish_reason is a clean end of stream", gotErr)
	}
	if finishes != 1 {
		t.Fatalf("EventFinish count = %d, want 1 (fallback emitFinish(\"stop\"))", finishes)
	}
}

// TestStreamEventsReasoningWithBlankLinesStaysReasoning 回归：思考内容内部携带空行
// （\n\n）时，解析层不得把空行之后的思考内容误判为"思考结束"转入正文——分流严格按
// SSE delta 的 JSON 字段（reasoning_content/reasoning/thinking → 思考，content → 正文），
// 与文本内容中的换行无关。此前怀疑"思考中出现 \n\n 会被切进正文"，本测试固定该行为。
func TestStreamEventsReasoningWithBlankLinesStaysReasoning(t *testing.T) {
	sse := strings.Join([]string{
		`data: {"choices":[{"index":0,"delta":{"reasoning_content":"第一段思考"}}]}`,
		`data: {"choices":[{"index":0,"delta":{"reasoning_content":"\n\n第二段思考\n\n第三段思考"}}]}`,
		`data: {"choices":[{"index":0,"delta":{"content":"正文开始"}}]}`,
		`data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
		`data: [DONE]`,
		``,
	}, "\n")

	p := &OpenAIProvider{}
	ch := make(chan StreamEvent, 16)
	go p.streamEvents(io.NopCloser(strings.NewReader(sse)), ch)

	var reasoning, text, finishes int
	var reasoningText string
	for evt := range ch {
		switch evt.Type {
		case EventReasoning:
			reasoning++
			reasoningText += evt.Text
		case EventTextDelta:
			text++
			if evt.Text != "正文开始" {
				t.Fatalf("unexpected text delta: %q", evt.Text)
			}
		case EventFinish:
			finishes++
		}
	}

	if reasoning != 2 {
		t.Fatalf("EventReasoning count = %d, want 2", reasoning)
	}
	if !strings.Contains(reasoningText, "\n\n第二段思考\n\n第三段思考") {
		t.Fatalf("reasoning text lost content around blank lines: %q", reasoningText)
	}
	if text != 1 {
		t.Fatalf("EventTextDelta count = %d, want 1", text)
	}
	if finishes != 1 {
		t.Fatalf("EventFinish count = %d, want 1", finishes)
	}
}

// TestStreamEventsJoinsSplitDataLine 覆盖网关把一条 data 行按固定字节长度切成
// 多行的场景：单行 JSON 无法解析，跨行拼接后应恢复出完整内容。
func TestStreamEventsJoinsSplitDataLine(t *testing.T) {
	full := `{"choices":[{"index":0,"delta":{"content":"Hello world"}}]}`
	mid := len(full) / 2
	sse := strings.Join([]string{
		"data: " + full[:mid],
		"data: " + full[mid:],
		`data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
		`data: [DONE]`,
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

// TestStreamEventsSkipsHeartbeatComments 覆盖心跳/注释行：`: ping`、`event: ping`
// 必须被跳过且不影响后续事件解析，也不清掉跨行拼接缓存（心跳可能插在拆散的
// data 半行中间——虽然罕见，但语义上只有空行才结束一条 SSE 事件）。
func TestStreamEventsSkipsHeartbeatComments(t *testing.T) {
	sse := strings.Join([]string{
		`: ping`,
		`event: ping`,
		`data: {"choices":[{"index":0,"delta":{"content":"Hi"}}]}`,
		`: keepalive`,
		`data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
		`data: [DONE]`,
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
	if got := text.String(); got != "Hi" {
		t.Fatalf("text = %q, want %q", got, "Hi")
	}
	if finishes != 1 {
		t.Fatalf("EventFinish count = %d, want 1", finishes)
	}
}
