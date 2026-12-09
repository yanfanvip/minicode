package agent

// 端到端回归测试：provider 上报 finish（如 stop）但整流零内容（无 text/reasoning/
// tool calls）时，RunLoop 必须自动重发流；持续零内容则落库为带 Error 的失败消息。
// 否则会持久化 finish="stop" 零 parts 的消息，前端据此显示「无回复」且无从重试。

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

// zeroContentMockProvider 前两轮只发 finish=stop（零内容），第三轮返回正文。
type zeroContentMockProvider struct {
	calls int
}

func (m *zeroContentMockProvider) ID() string { return "mock" }

func (m *zeroContentMockProvider) Models() []provider.ModelInfo {
	return []provider.ModelInfo{{ID: "mock-model"}}
}

func (m *zeroContentMockProvider) StreamChat(ctx context.Context, req provider.StreamRequest) (<-chan provider.StreamEvent, error) {
	// 后台 handoff 摘要请求与主流程无关：不计入 calls，直接正常收尾。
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
	m.calls++
	n := m.calls
	ch := make(chan provider.StreamEvent, 8)
	go func() {
		defer close(ch)
		if n <= 2 {
			// 模拟网关偶发返回"正常完成但零内容"。
			f := "stop"
			ch <- provider.StreamEvent{Type: provider.EventFinish, FinishReason: &f}
			return
		}
		ch <- provider.StreamEvent{Type: provider.EventTextDelta, Text: "重试后恢复"}
		f := "stop"
		ch <- provider.StreamEvent{Type: provider.EventFinish, FinishReason: &f}
	}()
	return ch, nil
}

// alwaysEmptyMockProvider 每一轮都只发 finish=stop。
type alwaysEmptyMockProvider struct{ calls int }

func (m *alwaysEmptyMockProvider) ID() string { return "mock" }

func (m *alwaysEmptyMockProvider) Models() []provider.ModelInfo {
	return []provider.ModelInfo{{ID: "mock-model"}}
}

func (m *alwaysEmptyMockProvider) StreamChat(ctx context.Context, req provider.StreamRequest) (<-chan provider.StreamEvent, error) {
	// 后台 handoff 摘要请求与主流程无关：不计入 calls，直接正常收尾。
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
	m.calls++
	ch := make(chan provider.StreamEvent, 4)
	go func() {
		defer close(ch)
		f := "stop"
		ch <- provider.StreamEvent{Type: provider.EventFinish, FinishReason: &f}
	}()
	return ch, nil
}

type zeroContentFakeTool struct{}

func (zeroContentFakeTool) ID() string                  { return "noop" }
func (zeroContentFakeTool) Description() string         { return "noop" }
func (zeroContentFakeTool) Parameters() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (zeroContentFakeTool) Execute(ctx context.Context, args json.RawMessage, tctx tool.Context) (tool.Result, error) {
	return tool.Result{Title: "noop", Output: ""}, nil
}

func setupZeroContentSession(t *testing.T, dir string) (session.SessionID, *session.Store) {
	t.Helper()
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
		Title:       "zero-content",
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
	return sessID, store
}

func newZeroContentRunner(dir string, store *session.Store, p provider.Provider) *LoopRunner {
	reg := tool.NewRegistry()
	reg.Register(zeroContentFakeTool{})
	return &LoopRunner{
		Store:           store,
		Bus:             bus.New(64),
		Registry:        provider.NewRegistry(),
		DefaultProvider: p,
		Tools:           reg,
		Dir:             dir,
		MaxSteps:        6,
	}
}

// TestRunLoopRetriesZeroContentFinish 断言零内容 finish 触发自动重发：
// 前两轮空、第三轮有正文，最终消息必须带 text part 且无 error。
func TestRunLoopRetriesZeroContentFinish(t *testing.T) {
	dir := t.TempDir()
	sessID, store := setupZeroContentSession(t, dir)
	mock := &zeroContentMockProvider{}

	if err := newZeroContentRunner(dir, store, mock).RunLoop(context.Background(), sessID, "build", 0, 0, "none"); err != nil {
		t.Fatalf("RunLoop: %v", err)
	}
	// 等后台 handoff 摘要 goroutine 写完临时库，再做断言与清理。
	waitHandoffDone(t, sessID)
	if mock.calls < 3 {
		t.Fatalf("expected the stream to be re-issued after zero-content finishes, calls = %d", mock.calls)
	}

	msgs, err := store.GetMessages(sessID, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	var last *session.MessageWithParts
	for _, m := range msgs {
		if m.Info.Role == session.RoleAssistant {
			last = m
		}
	}
	if last == nil {
		t.Fatal("no assistant message persisted")
	}
	if last.Info.Error != nil {
		t.Fatalf("unexpected error on retried message: %v", *last.Info.Error)
	}
	var text string
	for _, p := range last.Parts {
		if p.Type == session.PartText {
			var td session.TextPartData
			if err := json.Unmarshal(p.Data, &td); err == nil {
				text += td.Text
			}
		}
	}
	if text == "" {
		t.Fatal("expected a text part after retry — empty parts render as 无回复")
	}
}

// TestRunLoopPersistErrorOnPersistentZeroContent 断言持续零内容最终落库为
// 带 Error 的消息（前端显示错误 + 重试按钮），而不是 finish="stop" 零 parts。
func TestRunLoopPersistErrorOnPersistentZeroContent(t *testing.T) {
	dir := t.TempDir()
	sessID, store := setupZeroContentSession(t, dir)
	mock := &alwaysEmptyMockProvider{}

	if err := newZeroContentRunner(dir, store, mock).RunLoop(context.Background(), sessID, "build", 0, 0, "none"); err != nil {
		t.Fatalf("RunLoop: %v", err)
	}
	// 等后台 handoff 摘要 goroutine 写完临时库，再做断言与清理。
	waitHandoffDone(t, sessID)

	msgs, err := store.GetMessages(sessID, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	var last *session.MessageWithParts
	for _, m := range msgs {
		if m.Info.Role == session.RoleAssistant {
			last = m
		}
	}
	if last == nil {
		t.Fatal("no assistant message persisted")
	}
	if last.Info.Error == nil {
		t.Fatal("persistent zero-content must surface as an error (otherwise the UI shows 无回复 with no retry)")
	}
	if last.Info.Finish == nil || *last.Info.Finish != "error" {
		finish := "<nil>"
		if last.Info.Finish != nil {
			finish = *last.Info.Finish
		}
		t.Fatalf("finish = %q, want error", finish)
	}
	// 至少重发过一次流，证明不是一次就放弃。
	if mock.calls < 2 {
		t.Fatalf("expected at least one re-issue before failing, calls = %d", mock.calls)
	}
}
