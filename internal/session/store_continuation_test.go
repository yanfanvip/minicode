package session

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/id"
)

// TestAppendContinuation_SealsAndAppends 验证「继续」重试不再删除截断回复：
// 截断消息保留在上下文（finish 改写为 stop、Error 清空），并追加一条带提示
// 文本的 user 消息。
func TestAppendContinuation_SealsAndAppends(t *testing.T) {
	s := setupStore(t)
	sid, ids := seedSession(t, s, 1) // 一条 user 消息

	now := time.Now().UnixMilli()
	truncated := "length"
	errText := "truncated"
	assistant := &MessageInfo{
		ID:        MessageID(id.NewMessageID()),
		SessionID: sid,
		Role:      RoleAssistant,
		Finish:    &truncated,
		Error:     &errText,
		CreatedAt: now + 1,
	}
	if err := s.CreateMessage(assistant); err != nil {
		t.Fatal(err)
	}
	textData, _ := json.Marshal(TextPartData{Text: "第二个 cherry-pick (28"})
	if err := s.CreatePart(&Part{
		ID:        PartID(id.NewPartID()),
		MessageID: assistant.ID,
		SessionID: sid,
		Type:      PartText,
		Data:      textData,
		CreatedAt: now + 1,
		UpdatedAt: now + 1,
	}); err != nil {
		t.Fatal(err)
	}

	userMsg := &MessageInfo{
		ID:        MessageID(id.NewMessageID()),
		SessionID: sid,
		Role:      RoleUser,
		ParentID:  &assistant.ID,
		CreatedAt: now + 2,
	}
	if err := s.AppendContinuation(sid, assistant.ID, "stop", userMsg, "继续（测试）"); err != nil {
		t.Fatalf("AppendContinuation: %v", err)
	}

	sealed, err := s.GetMessage(assistant.ID)
	if err != nil || sealed == nil {
		t.Fatalf("fetch sealed message: %v", err)
	}
	if sealed.Info.Finish == nil || *sealed.Info.Finish != "stop" {
		t.Fatalf("finish = %v, want stop", sealed.Info.Finish)
	}
	if sealed.Info.Error != nil {
		t.Fatalf("error = %v, want nil", *sealed.Info.Error)
	}

	msgs, err := s.GetMessages(sid, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 3 {
		t.Fatalf("expected 3 messages (user, assistant, continuation), got %d", len(msgs))
	}
	last := msgs[len(msgs)-1]
	if last.Info.ID != userMsg.ID || last.Info.Role != RoleUser {
		t.Fatalf("last message = %s/%s, want continuation %s", last.Info.ID, last.Info.Role, userMsg.ID)
	}
	if last.Info.ParentID == nil || *last.Info.ParentID != ids[0] && *last.Info.ParentID != assistant.ID {
		t.Fatalf("parentId = %v, want %s", last.Info.ParentID, assistant.ID)
	}
	if len(last.Parts) != 1 || last.Parts[0].Type != PartText {
		t.Fatalf("continuation parts = %#v, want one text part", last.Parts)
	}
	var data TextPartData
	if err := json.Unmarshal(last.Parts[0].Data, &data); err != nil {
		t.Fatal(err)
	}
	if data.Text != "继续（测试）" {
		t.Fatalf("continuation text = %q", data.Text)
	}
}

// TestAppendContinuation_UnknownMessage 失败时不留下半成品：目标消息不存在
// 时整体回滚，不产生 continuation 消息。
func TestAppendContinuation_UnknownMessage(t *testing.T) {
	s := setupStore(t)
	sid, _ := seedSession(t, s, 1)

	userMsg := &MessageInfo{
		ID:        MessageID(id.NewMessageID()),
		SessionID: sid,
		Role:      RoleUser,
		CreatedAt: time.Now().UnixMilli(),
	}
	if err := s.AppendContinuation(sid, MessageID("msg_missing"), "stop", userMsg, "继续"); err == nil {
		t.Fatal("expected error for unknown message")
	}
	msgs, err := s.GetMessages(sid, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 {
		t.Fatalf("expected rollback (1 message), got %d", len(msgs))
	}
}

// TestAppendContinuation_DropsMessagesAfter 继续点位于中间时，其后消息被丢弃，
// 截断消息本身保留——语义等同原来的 DeleteMessagesFrom，但不丢截断内容。
func TestAppendContinuation_DropsMessagesAfter(t *testing.T) {
	s := setupStore(t)
	sid, _ := seedSession(t, s, 1)

	now := time.Now().UnixMilli()
	truncated := "length"
	assistant := &MessageInfo{
		ID:        MessageID(id.NewMessageID()),
		SessionID: sid,
		Role:      RoleAssistant,
		Finish:    &truncated,
		CreatedAt: now + 1,
	}
	if err := s.CreateMessage(assistant); err != nil {
		t.Fatal(err)
	}
	stale := &MessageInfo{
		ID:        MessageID(id.NewMessageID()),
		SessionID: sid,
		Role:      RoleUser,
		CreatedAt: now + 2,
	}
	if err := s.CreateMessage(stale); err != nil {
		t.Fatal(err)
	}

	userMsg := &MessageInfo{
		ID:        MessageID(id.NewMessageID()),
		SessionID: sid,
		Role:      RoleUser,
		ParentID:  &assistant.ID,
		CreatedAt: time.Now().UnixMilli(),
	}
	if err := s.AppendContinuation(sid, assistant.ID, "stop", userMsg, "继续"); err != nil {
		t.Fatalf("AppendContinuation: %v", err)
	}

	msgs, err := s.GetMessages(sid, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 3 {
		t.Fatalf("expected user + assistant + continuation, got %d", len(msgs))
	}
	for _, m := range msgs {
		if m.Info.ID == stale.ID {
			t.Fatal("stale message after the truncated reply must be dropped")
		}
	}
	if msgs[1].Info.ID != assistant.ID {
		t.Fatalf("truncated reply must survive at position 1, got %s", msgs[1].Info.ID)
	}
}
