package agent

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/bus"
	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

// seedTruncatedSession 建一个「user 提问 + 被输出预算截断的 assistant 回复」
// 的最小会话，返回 store 与截断消息 ID。
func seedTruncatedSession(t *testing.T) (*session.Store, session.SessionID, session.MessageID) {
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
		Title:       "truncated",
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
	textData, _ := json.Marshal(session.TextPartData{Text: "帮我写一份说明"})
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

	finish := "length"
	assistantMsg := &session.MessageInfo{
		ID:        session.NewMessageID(),
		SessionID: sessID,
		Role:      session.RoleAssistant,
		ParentID:  &userMsg.ID,
		Finish:    &finish,
		CreatedAt: session.Now(),
	}
	if err := store.CreateMessage(assistantMsg); err != nil {
		t.Fatal(err)
	}
	partialData, _ := json.Marshal(session.TextPartData{Text: "前半段正文"})
	if err := store.CreatePart(&session.Part{
		ID:        session.NewPartID(),
		MessageID: assistantMsg.ID,
		SessionID: sessID,
		Type:      session.PartText,
		Data:      partialData,
		CreatedAt: session.Now(),
		UpdatedAt: session.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	return store, sessID, assistantMsg.ID
}

// TestAppendTruncationContinuationKeepsPartialReply 回归：loop 内截断自动重试
// 不再「先删截断消息再重发」——那样用户已经看到的正文会被丢掉，重发失败时更
// 无从恢复。现在的做法是同事务封存截断回复（finish=stop）+ 追加续写指令。
func TestAppendTruncationContinuationKeepsPartialReply(t *testing.T) {
	store, sessID, assistantID := seedTruncatedSession(t)
	b := bus.New(16)
	events := b.SubscribeAll()
	lr := &LoopRunner{Store: store, Bus: b}

	before, err := store.GetMessages(sessID, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(before) != 2 {
		t.Fatalf("seed messages = %d, want 2", len(before))
	}
	lr.appendTruncationContinuation(context.Background(), sessID, before[len(before)-1], "build")

	// 截断的正文必须还在，且已封存为正常结束（横幅消失、历史可回放）。
	after, err := store.GetMessages(sessID, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != 3 {
		t.Fatalf("messages after continuation = %d, want 3 (partial reply kept + prompt)", len(after))
	}
	truncated := after[1]
	if truncated.Info.ID != assistantID {
		t.Fatalf("second message = %s, want the truncated reply %s", truncated.Info.ID, assistantID)
	}
	if truncated.Info.Finish == nil || *truncated.Info.Finish != "stop" {
		t.Fatalf("truncated reply finish = %v, want stop (sealed so it stays replayable)", truncated.Info.Finish)
	}
	if !hasAssistantOutput(truncated) {
		t.Fatal("partial reply text was lost")
	}

	// 续写指令：user 角色、Internal 标记（延续当前 turn，不重置 turn 起点）。
	prompt := after[2]
	if prompt.Info.Role != session.RoleUser {
		t.Fatalf("continuation role = %s, want user", prompt.Info.Role)
	}
	if prompt.Info.ParentID == nil || *prompt.Info.ParentID != assistantID {
		t.Fatalf("continuation parent = %v, want %s", prompt.Info.ParentID, assistantID)
	}
	if prompt.Info.Metadata == nil || !prompt.Info.Metadata.Internal {
		t.Fatal("continuation prompt must be marked internal (extends the current turn)")
	}
	var promptText strings.Builder
	for _, p := range prompt.Parts {
		if p.Type != session.PartText {
			continue
		}
		var data session.TextPartData
		if err := json.Unmarshal(p.Data, &data); err == nil {
			promptText.WriteString(data.Text)
		}
	}
	if !strings.Contains(promptText.String(), "继续") {
		t.Fatalf("continuation prompt text = %q", promptText.String())
	}

	// turn 起点仍是原来的 user 提问（索引 0）：续写指令不算新的用户输入。若它
	// 没有 Internal 标记，封存后的 assistant 会被当成 turn 结束，turn 起点移到
	// 索引 2——memory 模式下本次请求就只剩这句指令，截断前后的上下文全被切掉。
	if isTurnStartUserMessage(prompt) {
		t.Fatal("continuation prompt must not open a new turn")
	}
	if got := findTurnStartIndex(after); got != 0 {
		t.Fatalf("turn start = %d, want 0 (the original user prompt)", got)
	}

	// 两个 message.updated 事件：封存的截断回复 + 新续写指令。
	updated := 0
	for len(events) > 0 {
		evt := <-events
		if evt.Type == "message.updated" {
			updated++
		}
	}
	if updated != 2 {
		t.Fatalf("message.updated events = %d, want 2", updated)
	}
}

// TestAppendTruncationContinuationFallsBackGracefully 会话/消息不存在时（DB 层
// 报错）不 panic，也不改动已有内容——重试计数仍由调用方收敛。
func TestAppendTruncationContinuationFallsBackGracefully(t *testing.T) {
	store, sessID, assistantID := seedTruncatedSession(t)
	lr := &LoopRunner{Store: store, Bus: bus.New(16)}

	ghost := &session.MessageWithParts{
		Info:  session.MessageInfo{ID: session.NewMessageID(), SessionID: sessID, Role: session.RoleAssistant},
		Parts: nil,
	}
	lr.appendTruncationContinuation(context.Background(), sessID, ghost, "build")

	msgs, err := store.GetMessages(sessID, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 {
		t.Fatalf("messages = %d, want unchanged 2", len(msgs))
	}
	if msgs[1].Info.ID != assistantID {
		t.Fatalf("unexpected tail message %s", msgs[1].Info.ID)
	}
}
