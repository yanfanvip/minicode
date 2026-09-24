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

// TestRecoverAllStuckMessagesSkipsFinishedSessions locks in the perf fix: a session
// with no unfinished assistant message and no pending/running tool part must never
// be visited by RecoverStuckMessages's expensive GetMessages(200)+parts load — the
// SQL pre-filter should exclude it entirely, and its finished message must be
// untouched by the batch run.
func TestRecoverAllStuckMessagesSkipsFinishedSessions(t *testing.T) {
	store := setupStore(t)
	dir := t.TempDir()

	stuckSess := &Session{ID: SessionID(id.NewSessionID()), Directory: dir, CreatedAt: Now(), UpdatedAt: Now()}
	doneSess := &Session{ID: SessionID(id.NewSessionID()), Directory: dir, CreatedAt: Now(), UpdatedAt: Now()}
	if err := store.Create(stuckSess); err != nil {
		t.Fatal(err)
	}
	if err := store.Create(doneSess); err != nil {
		t.Fatal(err)
	}

	stuckMsg := &MessageInfo{ID: MessageID(id.NewMessageID()), SessionID: stuckSess.ID, Role: RoleAssistant, CreatedAt: Now()}
	if err := store.CreateMessage(stuckMsg); err != nil {
		t.Fatal(err)
	}

	finish := "stop"
	doneMsg := &MessageInfo{ID: MessageID(id.NewMessageID()), SessionID: doneSess.ID, Role: RoleAssistant, Finish: &finish, CreatedAt: Now()}
	if err := store.CreateMessage(doneMsg); err != nil {
		t.Fatal(err)
	}

	candidates, err := store.stuckCandidateSessionIDs(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 1 || candidates[0] != stuckSess.ID {
		t.Fatalf("candidates = %v, want only %v", candidates, stuckSess.ID)
	}

	result, err := store.RecoverAllStuckMessages(dir)
	if err != nil {
		t.Fatal(err)
	}
	if result.MessagesAborted != 1 {
		t.Fatalf("MessagesAborted = %d, want 1", result.MessagesAborted)
	}

	doneAfter, err := store.GetMessages(doneSess.ID, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(doneAfter) != 1 || doneAfter[0].Info.Finish == nil || *doneAfter[0].Info.Finish != "stop" {
		t.Fatalf("finished session's message was touched: %+v", doneAfter[0].Info)
	}
}
