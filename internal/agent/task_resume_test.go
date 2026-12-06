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

// captureProvider records every request. The first call is the previous-
// session summarizer and answers SUMMARY-DIGEST; later calls are the chat
// reply (plain text + finish=stop).
type captureProvider struct {
	calls int
	reqs  []provider.StreamRequest
}

func (m *captureProvider) ID() string { return "mock" }
func (m *captureProvider) Models() []provider.ModelInfo {
	return []provider.ModelInfo{{ID: "mock-model"}}
}
func (m *captureProvider) StreamChat(ctx context.Context, req provider.StreamRequest) (<-chan provider.StreamEvent, error) {
	m.calls++
	m.reqs = append(m.reqs, req)
	text := "回复"
	if m.calls == 1 {
		text = "SUMMARY-DIGEST"
	}
	ch := make(chan provider.StreamEvent, 4)
	go func() {
		defer close(ch)
		ch <- provider.StreamEvent{Type: provider.EventTextDelta, Text: text}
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
	sessID := createResumeSession(t, store, dir, "resume")
	return store, sessID, dir
}

func createResumeSession(t *testing.T, store *session.Store, dir, title string) session.SessionID {
	t.Helper()
	id := session.NewSessionID()
	now := session.Now()
	// 生产语义：ProjectID 即项目目录，loop 的 dataDir 取 ProjectID 并按
	// directory 列匹配历史会话 —— 常规会话二者相同。
	if err := store.Create(&session.Session{
		ID:          id,
		ProjectID:   dir,
		Directory:   dir,
		Title:       title,
		SessionType: "build",
		CreatedAt:   now,
		UpdatedAt:   now,
	}); err != nil {
		t.Fatal(err)
	}
	return id
}

func addResumeMessage(t *testing.T, store *session.Store, sessID session.SessionID, role session.MessageRole, text string) {
	t.Helper()
	msg := &session.MessageInfo{ID: session.NewMessageID(), SessionID: sessID, Role: role, CreatedAt: session.Now()}
	if err := store.CreateMessage(msg); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(session.TextPartData{Text: text})
	if err := store.CreatePart(&session.Part{ID: session.NewPartID(), MessageID: msg.ID, SessionID: sessID,
		Type: session.PartText, Data: data, CreatedAt: session.Now(), UpdatedAt: session.Now()}); err != nil {
		t.Fatal(err)
	}
}

func runResumeLoop(t *testing.T, store *session.Store, dir string, sessID session.SessionID, mock *captureProvider) {
	t.Helper()
	reg := tool.NewRegistry()
	reg.Register(tool.NewTaskSummaryTool(store))
	lr := &LoopRunner{
		Store: store, Bus: bus.New(64), Registry: provider.NewRegistry(),
		DefaultProvider: mock, Tools: reg, Dir: dir, MaxSteps: 10,
	}
	if err := lr.RunLoop(context.Background(), sessID, "build", 0, 0, "none"); err != nil {
		t.Fatalf("RunLoop: %v", err)
	}
}

// reqHasBlock reports whether any recorded request carries the L1 block title
// (L1 rides inside the user message text, not StreamRequest.SessionSummary).
func reqHasBlock(mock *captureProvider, title string) bool {
	return strings.Contains(reqText(mock), title)
}

// reqText concatenates every request's message payload as searchable text.
func reqText(mock *captureProvider) string {
	var sb strings.Builder
	for _, req := range mock.reqs {
		b, _ := json.Marshal(req.Messages)
		sb.Write(b)
	}
	return sb.String()
}

// TestFirstTurnSummarizesPreviousSession 验证：新会话首轮把同目录上一会话
// 的内容总结（仅摘要，不带原文）注入 L1；结束时不做任何补写操作，一次回复即结束。
func TestFirstTurnSummarizesPreviousSession(t *testing.T) {
	store, sessID, dir := setupResumeTest(t)

	// 上一会话：有来有回的对话内容。
	prevID := createResumeSession(t, store, dir, "上次任务")
	addResumeMessage(t, store, prevID, session.RoleUser, "实现登录功能")
	addResumeMessage(t, store, prevID, session.RoleAssistant, "已实现 auth.go 的登录逻辑")

	addResumeMessage(t, store, sessID, session.RoleUser, "继续")

	mock := &captureProvider{}
	runResumeLoop(t, store, dir, sessID, mock)

	if !reqHasBlock(mock, previousSessionBlockTitle) {
		t.Fatalf("previous session summary block missing from L1: %s", reqText(mock))
	}
	// 摘要内容来自总结调用的输出；上一会话原文只进总结器输入，
	// 不得进入后续回复请求的上下文。
	joined := reqText(mock)
	if !strings.Contains(joined, "SUMMARY-DIGEST") {
		t.Fatal("summary digest missing from L1")
	}
	var reply strings.Builder
	for _, req := range mock.reqs[1:] {
		b, _ := json.Marshal(req.Messages)
		reply.Write(b)
	}
	if strings.Contains(reply.String(), "已实现 auth.go 的登录逻辑") {
		t.Fatal("raw previous messages leaked into reply context")
	}
	// 无补写循环：1 次总结 + 1 次回复即结束（无 internal nudge）。
	if mock.calls != 2 {
		t.Fatalf("llm calls = %d, want 2 (summary + one reply, no nudges)", mock.calls)
	}
	msgs, err := store.GetMessages(sessID, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		if isInternalMessage(m) {
			t.Fatal("internal nudge message must not be injected")
		}
	}
}

// TestPreviousSessionSummaryFirstTurnOnly 验证：摘要只注入首轮；同会话第二轮
// 不再重复总结上一会话。
func TestPreviousSessionSummaryFirstTurnOnly(t *testing.T) {
	store, sessID, dir := setupResumeTest(t)

	prevID := createResumeSession(t, store, dir, "上次任务")
	addResumeMessage(t, store, prevID, session.RoleUser, "实现登录功能")
	addResumeMessage(t, store, prevID, session.RoleAssistant, "已实现")

	addResumeMessage(t, store, sessID, session.RoleUser, "第一轮")
	mock1 := &captureProvider{}
	runResumeLoop(t, store, dir, sessID, mock1)
	if !reqHasBlock(mock1, previousSessionBlockTitle) {
		t.Fatal("first turn should carry the previous session summary")
	}

	addResumeMessage(t, store, sessID, session.RoleUser, "第二轮")
	mock2 := &captureProvider{}
	runResumeLoop(t, store, dir, sessID, mock2)
	if reqHasBlock(mock2, previousSessionBlockTitle) {
		t.Fatal("later turns must not repeat the previous session summary")
	}
}

// TestPreviousSessionSummaryWindow 验证：超过 3 天窗口的上一会话不总结。
func TestPreviousSessionSummaryWindow(t *testing.T) {
	store, sessID, dir := setupResumeTest(t)

	prevID := createResumeSession(t, store, dir, "很早以前")
	addResumeMessage(t, store, prevID, session.RoleUser, "古老的任务")
	addResumeMessage(t, store, prevID, session.RoleAssistant, "古老的结果")
	// 把上一会话整体挪出 3 天窗口。
	stale := session.Now() - session.TaskRunSummaryWindowMs - 60_000
	if err := store.Update(&session.Session{
		ID: prevID, ProjectID: "proj", Directory: dir, Title: "很早以前",
		SessionType: "build", CreatedAt: stale, UpdatedAt: stale,
	}); err != nil {
		t.Fatal(err)
	}

	addResumeMessage(t, store, sessID, session.RoleUser, "继续")
	mock := &captureProvider{}
	runResumeLoop(t, store, dir, sessID, mock)
	if reqHasBlock(mock, previousSessionBlockTitle) {
		t.Fatal("stale session (older than 3 days) must not be summarized")
	}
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

	// turn-end assistant 后紧跟 internal 消息 → turn 未结束（延续同一 turn，
	// 旧版补写提醒遗留数据兼容）。
	msgs := []*session.MessageWithParts{mk("m0", session.RoleUser, false), mk("m1", session.RoleAssistant, false), mk("m2", session.RoleUser, true)}
	if isTurnEndAt(msgs, 1) {
		t.Fatal("turn must not end before an internal message")
	}
	// 无 internal 消息时正常判定 turn 结束。
	msgs = []*session.MessageWithParts{mk("m0", session.RoleUser, false), mk("m1", session.RoleAssistant, false)}
	if !isTurnEndAt(msgs, 1) {
		t.Fatal("turn must end at the stop assistant")
	}
}
