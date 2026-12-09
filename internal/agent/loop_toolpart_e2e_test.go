package agent

// 端到端回归测试：驱动真实 RunLoop（mock provider + fake tool），断言
// tool part 持久化后 Tool/CallID 不丢失，且下一轮请求的 messages 不会出现
// 连续 assistant 消息（llama.cpp 等严格 provider 会以 400 拒绝：
// "Cannot have 2 or more assistant messages at the end of the list."）。

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/bus"
	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/provider"
	"github.com/prasenjeet-symon/minicode/internal/session"
	"github.com/prasenjeet-symon/minicode/internal/tool"
)

type e2eMockProvider struct {
	calls []provider.StreamRequest
	round int
}

func (m *e2eMockProvider) ID() string { return "mock" }

func (m *e2eMockProvider) Models() []provider.ModelInfo {
	return []provider.ModelInfo{{ID: "mock-model"}}
}

func (m *e2eMockProvider) StreamChat(ctx context.Context, req provider.StreamRequest) (<-chan provider.StreamEvent, error) {
	// 后台 handoff 摘要请求与主流程无关：不计入 calls/round，直接正常收尾。
	if isSummaryRequest(req) {
		ch := make(chan provider.StreamEvent, 2)
		go func() {
			defer close(ch)
			ch <- provider.StreamEvent{Type: provider.EventTextDelta, Text: "ok"}
			f := "stop"
			ch <- provider.StreamEvent{Type: provider.EventFinish, FinishReason: &f}
		}()
		return ch, nil
	}
	m.calls = append(m.calls, req)
	round := m.round
	m.round++
	ch := make(chan provider.StreamEvent, 16)
	go func() {
		defer close(ch)
		switch round {
		case 0:
			ch <- provider.StreamEvent{Type: provider.EventReasoning, Text: "让我查一下"}
			ch <- provider.StreamEvent{
				Type:       provider.EventToolCallStart,
				ToolCallID: "call_abc",
				ToolName:   "read",
				ToolInput:  json.RawMessage(`{"x"`),
			}
			ch <- provider.StreamEvent{Type: provider.EventToolCallDelta, ToolCallID: "call_abc", ToolInput: json.RawMessage(`:1}`)}
			ch <- provider.StreamEvent{Type: provider.EventToolCallEnd, ToolCallID: "call_abc"}
			f := "tool_calls"
			ch <- provider.StreamEvent{Type: provider.EventFinish, FinishReason: &f}
		case 1:
			ch <- provider.StreamEvent{Type: provider.EventTextDelta, Text: "我需要再查一下。\n"}
			ch <- provider.StreamEvent{
				Type:       provider.EventToolCallStart,
				ToolCallID: "call_def",
				ToolName:   "read",
				ToolInput:  json.RawMessage(`{"y":2}`),
			}
			ch <- provider.StreamEvent{Type: provider.EventToolCallEnd, ToolCallID: "call_def"}
			f := "tool_calls"
			ch <- provider.StreamEvent{Type: provider.EventFinish, FinishReason: &f}
		default:
			ch <- provider.StreamEvent{Type: provider.EventTextDelta, Text: "完成"}
			f := "stop"
			ch <- provider.StreamEvent{Type: provider.EventFinish, FinishReason: &f}
		}
	}()
	return ch, nil
}

type e2eFakeTool struct{}

func (e2eFakeTool) ID() string                  { return "read" }
func (e2eFakeTool) Description() string         { return "fake tool for e2e test" }
func (e2eFakeTool) Parameters() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (e2eFakeTool) Execute(ctx context.Context, args json.RawMessage, tctx tool.Context) (tool.Result, error) {
	return tool.Result{Title: "fake", Output: "fake output"}, nil
}

func TestRunLoopToolPartKeepsToolAndCallID(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	store := session.NewStore(database)

	sessID := session.NewSessionID()
	if err := store.Create(&session.Session{
		ID:          sessID,
		ProjectID:   "proj",
		Directory:   dir,
		Title:       "e2e",
		SessionType: "build",
	}); err != nil {
		t.Fatal(err)
	}
	userMsg := &session.MessageInfo{
		ID:        session.NewMessageID(),
		SessionID: sessID,
		Role:      session.RoleUser,
		CreatedAt: session.Now(),
	}
	if err := store.CreateMessage(userMsg); err != nil {
		t.Fatal(err)
	}
	textData, _ := json.Marshal(session.TextPartData{Text: "hi"})
	if err := store.CreatePart(&session.Part{
		ID:        session.NewPartID(),
		MessageID: userMsg.ID,
		SessionID: sessID,
		Type:      session.PartText,
		Data:      textData,
		CreatedAt: session.Now(),
		UpdatedAt: session.Now(),
	}); err != nil {
		t.Fatal(err)
	}

	mock := &e2eMockProvider{}
	reg := tool.NewRegistry()
	reg.Register(e2eFakeTool{})

	lr := &LoopRunner{
		Store:           store,
		Bus:             bus.New(64),
		Registry:        provider.NewRegistry(),
		DefaultProvider: mock,
		Tools:           reg,
		Dir:             dir,
		MaxSteps:        10,
	}

	if err := lr.RunLoop(context.Background(), sessID, "build", 0, 0, "none"); err != nil {
		t.Fatalf("RunLoop: %v", err)
	}
	// 等后台 handoff 摘要 goroutine 写完临时库，再做断言与清理。
	waitHandoffDone(t, sessID)

	// 1) tool part 持久化后 Tool/CallID 不能丢
	msgs, err := store.GetMessages(sessID, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	foundToolPart := 0
	for _, m := range msgs {
		var partTypes []string
		for _, p := range m.Parts {
			partTypes = append(partTypes, string(p.Type))
		}
		finish := "<nil>"
		if m.Info.Finish != nil {
			finish = *m.Info.Finish
		}
		t.Logf("msg role=%s finish=%s parts=%v", m.Info.Role, finish, partTypes)
		for _, p := range m.Parts {
			if p.Type != session.PartTool {
				continue
			}
			foundToolPart++
			var td session.ToolPartData
			if err := json.Unmarshal(p.Data, &td); err != nil {
				t.Fatalf("unmarshal tool part: %v", err)
			}
			t.Logf("tool part msgRole=%s raw=%s", m.Info.Role, p.Data)
			if td.Tool != "read" {
				t.Errorf("tool part Tool = %q, want read", td.Tool)
			}
			if td.CallID != "call_abc" && td.CallID != "call_def" {
				t.Errorf("tool part CallID = %q, want call_abc/call_def", td.CallID)
			}
		}
	}
	if foundToolPart < 3 {
		t.Fatalf("expect tool call parts + tool result parts, got %d", foundToolPart)
	}

	// 2) 后续请求必须包含 tool_calls/tool 消息，且不能以连续 assistant 结尾
	if len(mock.calls) < 3 {
		t.Fatalf("expected 3 llm calls, got %d", len(mock.calls))
	}
	for i := 1; i < len(mock.calls); i++ {
		out := mock.calls[i].Messages
		var roles []string
		for _, m := range out {
			roles = append(roles, m.Role)
		}
		t.Logf("request #%d roles=%v msgs=%+v", i+1, roles, out)
		hasAssistantToolCalls := false
		hasToolResult := false
		for _, m := range out {
			if m.Role == "assistant" && len(m.ToolCalls) > 0 {
				hasAssistantToolCalls = true
			}
			if m.Role == "tool" && m.ToolCallID != "" {
				hasToolResult = true
			}
		}
		if !hasAssistantToolCalls {
			t.Errorf("request #%d lost assistant tool_calls message: %+v", i+1, out)
		}
		if !hasToolResult {
			t.Errorf("request #%d lost role=tool result message: %+v", i+1, out)
		}
		if n := len(out); n >= 2 && out[n-1].Role == "assistant" && out[n-2].Role == "assistant" {
			t.Errorf("request #%d ends with consecutive assistant messages: %+v", i+1, out)
		}
	}
}

// corruptToolPart simulates legacy DB damage: Tool/CallID wiped (and optionally
// a malformed streamed input) on an otherwise complete tool part.
func corruptToolPart(callID, input string) json.RawMessage {
	b, _ := json.Marshal(session.ToolPartData{
		Tool:   "",
		CallID: "",
		State: session.ToolState{
			Status: session.ToolCompleted,
			Input:  json.RawMessage(input),
			Output: &callID,
		},
	})
	return b
}

// TestConvertMessagesLegacyCorruptToolParts verifies that history damaged by the
// old nil-Data bug (Tool/CallID wiped) can no longer produce empty assistant
// messages or consecutive assistant messages — llama.cpp rejects such a request
// with 400 "Cannot have 2 or more assistant messages at the end of the list."
func TestConvertMessagesLegacyCorruptToolParts(t *testing.T) {
	msgs := []*session.MessageWithParts{
		{Info: session.MessageInfo{ID: "m1", Role: session.RoleUser}, Parts: []session.Part{
			{Type: session.PartText, Data: jsonTextPart("hi")},
		}},
		{Info: session.MessageInfo{ID: "m2", Role: session.RoleAssistant}, Parts: []session.Part{
			{Type: session.PartTool, Data: corruptToolPart("out1", `{"x":1}`)},
		}},
		{Info: session.MessageInfo{ID: "m3", Role: session.RoleUser}, Parts: []session.Part{
			{Type: session.PartTool, Data: corruptToolPart("out1", `{"x":1}`)},
		}},
		{Info: session.MessageInfo{ID: "m4", Role: session.RoleAssistant}, Parts: []session.Part{
			{Type: session.PartText, Data: jsonTextPart("第一步结论")},
			{Type: session.PartTool, Data: corruptToolPart("out2", `{"y":2}`)},
		}},
		{Info: session.MessageInfo{ID: "m5", Role: session.RoleUser}, Parts: []session.Part{
			{Type: session.PartTool, Data: corruptToolPart("out2", `{"y":2}`)},
		}},
		{Info: session.MessageInfo{ID: "m6", Role: session.RoleAssistant}, Parts: []session.Part{
			{Type: session.PartText, Data: jsonTextPart("最终答案")},
		}},
	}

	out := convertMessages(msgs, messageConvertOpts{})
	if len(out) == 0 {
		t.Fatal("no messages converted")
	}
	for i, m := range out {
		if m.Role == "assistant" && len(m.Content) == 0 && len(m.ToolCalls) == 0 {
			t.Errorf("message #%d is an empty assistant message: %+v", i, m)
		}
		if i > 0 && m.Role == "assistant" && out[i-1].Role == "assistant" {
			t.Errorf("consecutive assistant messages at #%d: %+v", i, out)
		}
	}
	if out[len(out)-1].Role != "assistant" {
		t.Errorf("last message should be the final assistant text, got %q", out[len(out)-1].Role)
	}
}
