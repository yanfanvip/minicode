package agent

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/bus"
	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/provider"
	"github.com/prasenjeet-symon/minicode/internal/session"
	"github.com/prasenjeet-symon/minicode/internal/tool"
)

// badArgsMockProvider 第一轮返回参数损坏（非法 JSON）的 tool call，第二轮
// 返回正常文本收尾 —— 模拟上游流拼接损坏后模型重新生成的恢复路径。
type badArgsMockProvider struct {
	calls []provider.StreamRequest
	round int
}

func (m *badArgsMockProvider) ID() string { return "mock" }

func (m *badArgsMockProvider) Models() []provider.ModelInfo {
	return []provider.ModelInfo{{ID: "mock-model"}}
}

func (m *badArgsMockProvider) StreamChat(ctx context.Context, req provider.StreamRequest) (<-chan provider.StreamEvent, error) {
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
			ch <- provider.StreamEvent{Type: provider.EventReasoning, Text: "我来写文件"}
			ch <- provider.StreamEvent{
				Type:       provider.EventToolCallStart,
				ToolCallID: "call_bad",
				ToolName:   "read",
				// 模拟上游流拼接损坏：参数是截断的非法 JSON。
				ToolInput: json.RawMessage(`{"path":"a.go`),
			}
			ch <- provider.StreamEvent{Type: provider.EventToolCallEnd, ToolCallID: "call_bad"}
			f := "tool_calls"
			ch <- provider.StreamEvent{Type: provider.EventFinish, FinishReason: &f}
		default:
			ch <- provider.StreamEvent{Type: provider.EventTextDelta, Text: "ok"}
			f := "stop"
			ch <- provider.StreamEvent{Type: provider.EventFinish, FinishReason: &f}
		}
	}()
	return ch, nil
}

// TestRunLoopRetriesCorruptedToolArgs 验证坏参数透明重试：tool call 参数不是
// 合法 JSON 时，整个损坏响应（含已落库文本/思考/tool part）被丢弃并自动重发
// 模型请求，用户不看到「参数不是合法 JSON」报错；重试后的正常响应正常完成。
func TestRunLoopRetriesCorruptedToolArgs(t *testing.T) {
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
		Title:       "badargs",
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

	mock := &badArgsMockProvider{}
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

	// 坏响应被透明重试：恰好多发一次模型请求。
	if len(mock.calls) != 2 {
		t.Fatalf("expect 2 llm calls (1 corrupted + 1 retry), got %d", len(mock.calls))
	}

	msgs, err := store.GetMessages(sessID, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	foundToolPart := 0
	sawOKText := false
	for _, m := range msgs {
		if m.Info.Error != nil && strings.Contains(*m.Info.Error, "参数不是合法 JSON") {
			t.Errorf("user must not see the JSON-arg error surfaced: %s", *m.Info.Error)
		}
		for _, p := range m.Parts {
			switch p.Type {
			case session.PartTool:
				foundToolPart++
			case session.PartText:
				var td session.TextPartData
				if err := json.Unmarshal(p.Data, &td); err == nil && td.Text == "ok" {
					sawOKText = true
				}
			}
		}
	}
	// 损坏的 tool call part 已随坏响应删除，未执行任何工具。
	if foundToolPart != 0 {
		t.Errorf("corrupted tool call must be dropped entirely, found %d tool parts", foundToolPart)
	}
	if !sawOKText {
		t.Error("retry response text missing from DB")
	}

	// 重发的请求不得携带坏的 tool_calls（损坏响应已整体丢弃）。
	if len(mock.calls) > 1 {
		for _, m := range mock.calls[1].Messages {
			if m.Role == "assistant" && len(m.ToolCalls) > 0 {
				t.Errorf("retry request must not carry the corrupted tool call: %+v", m.ToolCalls)
			}
		}
	}
}
