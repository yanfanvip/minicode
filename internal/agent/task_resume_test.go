package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/bus"
	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/provider"
	"github.com/prasenjeet-symon/minicode/internal/session"
	"github.com/prasenjeet-symon/minicode/internal/tool"
)

// captureProvider records every request. The first call answers the chat reply
// (plain text + finish=stop). Background handoff summaries also land here, so
// access is mutex-guarded.
type captureProvider struct {
	mu    sync.Mutex
	calls int
	reqs  []provider.StreamRequest
}

func (m *captureProvider) ID() string { return "mock" }
func (m *captureProvider) Models() []provider.ModelInfo {
	return []provider.ModelInfo{{ID: "mock-model"}}
}
func (m *captureProvider) StreamChat(ctx context.Context, req provider.StreamRequest) (<-chan provider.StreamEvent, error) {
	m.mu.Lock()
	m.calls++
	m.reqs = append(m.reqs, req)
	m.mu.Unlock()
	text := "回复"
	ch := make(chan provider.StreamEvent, 4)
	go func() {
		defer close(ch)
		ch <- provider.StreamEvent{Type: provider.EventTextDelta, Text: text}
		f := "stop"
		ch <- provider.StreamEvent{Type: provider.EventFinish, FinishReason: &f}
	}()
	return ch, nil
}

func (m *captureProvider) callCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls
}

func (m *captureProvider) snapshot() []provider.StreamRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]provider.StreamRequest(nil), m.reqs...)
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
	for _, req := range mock.snapshot() {
		b, _ := json.Marshal(req.Messages)
		sb.Write(b)
	}
	return sb.String()
}

// waitHandoffDone waits until no background handoff summarizer is running for
// the session, so assertions see the final persisted digest and the goroutine
// never outlives the test database.
func waitHandoffDone(t *testing.T, sessID session.SessionID) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, busy := handoffInFlight.Load(sessID); !busy {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("handoff summarizer for %s did not finish", sessID)
}

// TestFirstTurnCarriesStoredHandoffSummary 验证：新会话首轮直接把上一会话
// 已持久化的 handoff 摘要注入 L1 —— 一次 DB 读取，不调用总结器，不阻塞首轮。
func TestFirstTurnCarriesStoredHandoffSummary(t *testing.T) {
	store, sessID, dir := setupResumeTest(t)

	prevID := createResumeSession(t, store, dir, "上次任务")
	addResumeMessage(t, store, prevID, session.RoleUser, "实现登录功能")
	addResumeMessage(t, store, prevID, session.RoleAssistant, "已实现 auth.go 的登录逻辑")
	if err := store.SetHandoffSummary(prevID, "做完登录功能，剩测试未写"); err != nil {
		t.Fatal(err)
	}

	addResumeMessage(t, store, sessID, session.RoleUser, "继续")

	mock := &captureProvider{}
	runResumeLoop(t, store, dir, sessID, mock)
	waitHandoffDone(t, sessID)

	if !reqHasBlock(mock, previousSessionBlockTitle) {
		t.Fatalf("previous session summary block missing from L1: %s", reqText(mock))
	}
	joined := reqText(mock)
	if !strings.Contains(joined, "做完登录功能，剩测试未写") {
		t.Fatal("stored handoff digest missing from L1")
	}
	// 上一会话原文不得进入本轮上下文。
	if strings.Contains(joined, "已实现 auth.go 的登录逻辑") {
		t.Fatal("raw previous messages leaked into reply context")
	}
	// 首轮的第一个请求就是对话请求：没有任何同步总结调用挡在前面。
	snapshot := mock.snapshot()
	if len(snapshot) == 0 || strings.Contains(snapshot[0].BaseSystem, "总结生成器") {
		t.Fatalf("first request must be the chat turn, not a summarizer: %#v", snapshot)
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

// TestFirstTurnMechanicalFallbackAndBackgroundHandoff 验证：上一会话没有任何
// 已存摘要（上一轮中断/总结失败）时，首轮立即注入机械摘要（末尾请求+回复），
// 后台再生成正式 handoff 摘要供下一次会话使用。
func TestFirstTurnMechanicalFallbackAndBackgroundHandoff(t *testing.T) {
	store, sessID, dir := setupResumeTest(t)

	prevID := createResumeSession(t, store, dir, "上次任务")
	addResumeMessage(t, store, prevID, session.RoleUser, "实现登录功能")
	addResumeMessage(t, store, prevID, session.RoleAssistant, "已实现 auth.go 的登录逻辑")

	addResumeMessage(t, store, sessID, session.RoleUser, "继续")

	mock := &captureProvider{}
	runResumeLoop(t, store, dir, sessID, mock)

	joined := reqText(mock)
	if !reqHasBlock(mock, previousSessionBlockTitle) {
		t.Fatalf("mechanical fallback block missing from L1: %s", joined)
	}
	if !strings.Contains(joined, "最后的用户请求") || !strings.Contains(joined, "实现登录功能") {
		t.Fatalf("mechanical fallback should carry the last user request: %s", joined)
	}

	// 后台生成正式摘要并落库（带 [handoff] 前缀）。
	waitHandoffDone(t, prevID)
	prev, err := store.Get(prevID)
	if err != nil || prev == nil {
		t.Fatalf("get previous session: %v", err)
	}
	summary, ok := session.HandoffSummaryText(prev.TaskSummary)
	if !ok || summary == "" {
		t.Fatalf("background handoff digest not persisted: %q", prev.TaskSummary)
	}
	if !strings.HasPrefix(prev.TaskSummary, session.HandoffSummaryPrefix) {
		t.Fatalf("persisted digest must be marked as handoff: %q", prev.TaskSummary)
	}
}

// TestHandoffMechanicalFallbackOnSummarizerFailure 验证：总结器失败（上一轮
// 中断、上游超时）时，仍写入机械摘要而不是留空，且失败会保留重试机会。
func TestHandoffMechanicalFallbackOnSummarizerFailure(t *testing.T) {
	store, sessID, dir := setupResumeTest(t)
	sessID = createResumeSession(t, store, dir, "中断的任务")
	addResumeMessage(t, store, sessID, session.RoleUser, "实现导出功能")
	addResumeMessage(t, store, sessID, session.RoleAssistant, "已完成一半")

	lr := &LoopRunner{Store: store, Bus: bus.New(8), Registry: provider.NewRegistry(), Dir: dir}
	lr.scheduleHandoffSummary(context.Background(), &failingProvider{}, "mock-model", sessID)
	waitHandoffDone(t, sessID)

	sess, err := store.Get(sessID)
	if err != nil || sess == nil {
		t.Fatalf("get session: %v", err)
	}
	summary, ok := session.HandoffSummaryText(sess.TaskSummary)
	if !ok || summary == "" {
		t.Fatalf("mechanical fallback digest not written: %q", sess.TaskSummary)
	}
	if !strings.Contains(summary, "实现导出功能") {
		t.Fatalf("fallback digest should carry the last user request: %q", summary)
	}
	if v, _ := handoffFailures.Load(sessID); v == nil {
		t.Fatal("failure should be recorded for a later retry")
	}
}

// failingProvider always fails the stream so the summarizer path degrades to
// the mechanical digest.
type failingProvider struct{}

func (failingProvider) ID() string                   { return "fail" }
func (failingProvider) Models() []provider.ModelInfo { return []provider.ModelInfo{{ID: "fail-model"}} }
func (failingProvider) StreamChat(context.Context, provider.StreamRequest) (<-chan provider.StreamEvent, error) {
	return nil, fmt.Errorf("upstream unavailable")
}

// TestPreviousSessionSummaryFirstTurnOnly 验证：摘要只注入首轮；同会话第二轮
// 不再重复总结上一会话。
func TestPreviousSessionSummaryFirstTurnOnly(t *testing.T) {
	store, sessID, dir := setupResumeTest(t)

	prevID := createResumeSession(t, store, dir, "上次任务")
	addResumeMessage(t, store, prevID, session.RoleUser, "实现登录功能")
	addResumeMessage(t, store, prevID, session.RoleAssistant, "已实现")
	if err := store.SetHandoffSummary(prevID, "登录已完成"); err != nil {
		t.Fatal(err)
	}

	addResumeMessage(t, store, sessID, session.RoleUser, "第一轮")
	mock1 := &captureProvider{}
	runResumeLoop(t, store, dir, sessID, mock1)
	waitHandoffDone(t, sessID)
	if !reqHasBlock(mock1, previousSessionBlockTitle) {
		t.Fatal("first turn should carry the previous session summary")
	}

	addResumeMessage(t, store, sessID, session.RoleUser, "第二轮")
	mock2 := &captureProvider{}
	runResumeLoop(t, store, dir, sessID, mock2)
	waitHandoffDone(t, sessID)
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
	waitHandoffDone(t, sessID)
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
