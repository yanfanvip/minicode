package agent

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

// stopOnlyProvider always answers with plain text and finish=stop — the
// early-stop model that never writes its task end marker.
type stopOnlyProvider struct {
	calls int
}

func (m *stopOnlyProvider) ID() string { return "mock" }
func (m *stopOnlyProvider) Models() []provider.ModelInfo {
	return []provider.ModelInfo{{ID: "mock-model"}}
}
func (m *stopOnlyProvider) StreamChat(ctx context.Context, req provider.StreamRequest) (<-chan provider.StreamEvent, error) {
	m.calls++
	ch := make(chan provider.StreamEvent, 4)
	go func() {
		defer close(ch)
		ch <- provider.StreamEvent{Type: provider.EventTextDelta, Text: "done"}
		f := "stop"
		ch <- provider.StreamEvent{Type: provider.EventFinish, FinishReason: &f}
	}()
	return ch, nil
}

func setupResumeTest(t *testing.T) (*session.Store, session.SessionID, string) {
	t.Helper()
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
		Title:       "resume",
		SessionType: "build",
	}); err != nil {
		t.Fatal(err)
	}
	return store, sessID, dir
}

// TestRunLoopNudgesFinishMarker 验证：模型提前 stop 且未写结束标记时，loop 注入
// 补写提醒（internal 消息）强制模型调用 task_summary(action=finish)；补写预算耗尽
// 后正常退出，run 关闭为 unfinished 供下一轮续接。
func TestRunLoopNudgesFinishMarker(t *testing.T) {
	store, sessID, dir := setupResumeTest(t)
	msg := &session.MessageInfo{ID: session.NewMessageID(), SessionID: sessID, Role: session.RoleUser, CreatedAt: session.Now()}
	if err := store.CreateMessage(msg); err != nil {
		t.Fatal(err)
	}
	textData, _ := json.Marshal(session.TextPartData{Text: "做任务"})
	if err := store.CreatePart(&session.Part{ID: session.NewPartID(), MessageID: msg.ID, SessionID: sessID,
		Type: session.PartText, Data: textData, CreatedAt: session.Now(), UpdatedAt: session.Now()}); err != nil {
		t.Fatal(err)
	}

	mock := &stopOnlyProvider{}
	reg := tool.NewRegistry()
	reg.Register(tool.NewTaskSummaryTool(store))

	lr := &LoopRunner{
		Store: store, Bus: bus.New(64), Registry: provider.NewRegistry(),
		DefaultProvider: mock, Tools: reg, Dir: dir, MaxSteps: 10,
	}
	if err := lr.RunLoop(context.Background(), sessID, "build", 0, 0, "none"); err != nil {
		t.Fatalf("RunLoop: %v", err)
	}

	// 1 次原始响应 + maxFinishNudges 次补写提醒响应。
	if want := 1 + maxFinishNudges; mock.calls != want {
		t.Fatalf("llm calls = %d, want %d", mock.calls, want)
	}

	// 补写提醒是 internal 消息：不作为用户输入开新 turn。
	msgs, err := store.GetMessages(sessID, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	nudges := 0
	for _, m := range msgs {
		if isInternalMessage(m) {
			nudges++
		}
	}
	if nudges != maxFinishNudges {
		t.Fatalf("internal nudges = %d, want %d", nudges, maxFinishNudges)
	}
	// nudge 注入后 loop 重新构建请求时（末尾为 nudge，模型尚未回复），
	// turn 起点仍是原任务：nudge 不是用户输入，不得重置 turn。
	if idx := findTurnStartIndex(msgs[:len(msgs)-1]); idx != 0 {
		t.Fatalf("turn start = %d, want 0 (nudge must not reset the turn)", idx)
	}

	// 预算耗尽后 run 关闭为 unfinished（未写标记=中断），供下一轮续接。
	run, err := store.GetLatestTaskRun(sessID)
	if err != nil || run == nil {
		t.Fatal(err)
	}
	if run.Status != session.TaskRunUnfinished {
		t.Fatalf("run status = %s, want unfinished", run.Status)
	}
}

// TestRunLoopFinishMarkerEndsNormally 验证：模型写了结束标记后 loop 正常退出，
// run 为 done，且无补写提醒。
func TestRunLoopFinishMarkerEndsNormally(t *testing.T) {
	store, sessID, dir := setupResumeTest(t)
	msg := &session.MessageInfo{ID: session.NewMessageID(), SessionID: sessID, Role: session.RoleUser, CreatedAt: session.Now()}
	if err := store.CreateMessage(msg); err != nil {
		t.Fatal(err)
	}
	textData, _ := json.Marshal(session.TextPartData{Text: "做任务"})
	if err := store.CreatePart(&session.Part{ID: session.NewPartID(), MessageID: msg.ID, SessionID: sessID,
		Type: session.PartText, Data: textData, CreatedAt: session.Now(), UpdatedAt: session.Now()}); err != nil {
		t.Fatal(err)
	}

	mock := &finishMockProvider{}
	reg := tool.NewRegistry()
	reg.Register(tool.NewTaskSummaryTool(store))

	lr := &LoopRunner{
		Store: store, Bus: bus.New(64), Registry: provider.NewRegistry(),
		DefaultProvider: mock, Tools: reg, Dir: dir, MaxSteps: 10,
	}
	if err := lr.RunLoop(context.Background(), sessID, "build", 0, 0, "none"); err != nil {
		t.Fatalf("RunLoop: %v", err)
	}
	if mock.calls != 2 {
		t.Fatalf("llm calls = %d, want 2 (finish tool call + final reply)", mock.calls)
	}
	run, err := store.GetLatestTaskRun(sessID)
	if err != nil || run == nil {
		t.Fatal(err)
	}
	if run.Status != session.TaskRunDone {
		t.Fatalf("run status = %s, want done", run.Status)
	}
}

// finishMockProvider first calls task_summary(action=finish) then replies stop.
type finishMockProvider struct {
	calls int
}

func (m *finishMockProvider) ID() string { return "mock" }
func (m *finishMockProvider) Models() []provider.ModelInfo {
	return []provider.ModelInfo{{ID: "mock-model"}}
}
func (m *finishMockProvider) StreamChat(ctx context.Context, req provider.StreamRequest) (<-chan provider.StreamEvent, error) {
	m.calls++
	ch := make(chan provider.StreamEvent, 8)
	go func() {
		defer close(ch)
		if m.calls == 1 {
			args := json.RawMessage(`{"action":"finish"}`)
			ch <- provider.StreamEvent{Type: provider.EventToolCallStart, ToolCallID: "c1", ToolName: "task_summary", ToolInput: args}
			ch <- provider.StreamEvent{Type: provider.EventToolCallEnd, ToolCallID: "c1"}
			f := "tool_calls"
			ch <- provider.StreamEvent{Type: provider.EventFinish, FinishReason: &f}
			return
		}
		ch <- provider.StreamEvent{Type: provider.EventTextDelta, Text: "完成"}
		f := "stop"
		ch <- provider.StreamEvent{Type: provider.EventFinish, FinishReason: &f}
	}()
	return ch, nil
}

func TestIsInternalMessageAndTurnEnd(t *testing.T) {
	textData, _ := json.Marshal(session.TextPartData{Text: "x"})
	stop := "stop"
	mk := func(id string, role session.MessageRole, internal bool) *session.MessageWithParts {
		m := &session.MessageWithParts{
			Info:  session.MessageInfo{ID: session.MessageID(id), Role: role, CreatedAt: 1},
			Parts: []session.Part{{Type: session.PartText, Data: textData}},
		}
		if role == session.RoleAssistant {
			m.Info.Finish = &stop
		}
		if internal {
			m.Info.Metadata = &session.MessageMetadata{Internal: true}
		}
		return m
	}
	if !isInternalMessage(mk("a", session.RoleUser, true)) {
		t.Fatal("internal message not detected")
	}
	if isInternalMessage(mk("b", session.RoleUser, false)) {
		t.Fatal("plain user message misdetected as internal")
	}

	// turn-end assistant 后紧跟 internal nudge → turn 未结束（延续同一 turn）。
	msgs := []*session.MessageWithParts{mk("m0", session.RoleUser, false), mk("m1", session.RoleAssistant, false), mk("m2", session.RoleUser, true)}
	if isTurnEndAt(msgs, 1) {
		t.Fatal("turn must not end before an internal nudge")
	}
	// 无 nudge 时正常判定 turn 结束。
	msgs = []*session.MessageWithParts{mk("m0", session.RoleUser, false), mk("m1", session.RoleAssistant, false)}
	if !isTurnEndAt(msgs, 1) {
		t.Fatal("turn must end at the stop assistant")
	}
}
