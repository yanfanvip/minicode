package session

import (
	"encoding/json"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/id"
)

func TestRecoverStuckMessagesAbortsOrphans(t *testing.T) {
	store := setupStore(t)

	sess := &Session{
		ID:        SessionID(id.NewSessionID()),
		Directory: t.TempDir(),
		CreatedAt: Now(),
		UpdatedAt: Now(),
	}
	if err := store.Create(sess); err != nil {
		t.Fatal(err)
	}

	msg := &MessageInfo{
		ID:        MessageID(id.NewMessageID()),
		SessionID: sess.ID,
		Role:      RoleAssistant,
		CreatedAt: Now(),
	}
	if err := store.CreateMessage(msg); err != nil {
		t.Fatal(err)
	}

	toolData, _ := json.Marshal(ToolPartData{
		Tool:   "ask_user",
		CallID: "c1",
		State:  ToolState{Status: ToolRunning, Time: ToolTime{Start: Now()}},
	})
	part := &Part{
		ID:        PartID(id.NewPartID()),
		MessageID: msg.ID,
		SessionID: sess.ID,
		Type:      PartTool,
		Data:      toolData,
		CreatedAt: Now(),
		UpdatedAt: Now(),
	}
	if err := store.CreatePart(part); err != nil {
		t.Fatal(err)
	}

	got, err := store.RecoverStuckMessages(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.MessagesAborted != 1 || got.ToolsCancelled != 1 {
		t.Fatalf("unexpected recover result: %+v", got)
	}

	msgs, err := store.GetMessages(sess.ID, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || msgs[0].Info.Finish == nil || *msgs[0].Info.Finish != "aborted" {
		t.Fatalf("message not aborted: %+v", msgs[0].Info)
	}
	var td ToolPartData
	if err := json.Unmarshal(msgs[0].Parts[0].Data, &td); err != nil {
		t.Fatal(err)
	}
	if td.State.Status != ToolCompleted {
		t.Fatalf("tool status = %q, want completed", td.State.Status)
	}
	if td.State.Output == nil {
		t.Fatal("ask_user recovery should produce output")
	}
}
