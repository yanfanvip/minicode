package session

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"testing"
)

func setupQueueSession(t *testing.T, s *Store) SessionID {
	t.Helper()
	sid := NewSessionID()
	now := Now()
	if err := s.Create(&Session{
		ID: sid, ProjectID: "p", Directory: t.TempDir(), Title: "t",
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	return sid
}

func TestMarkAndTakeInjectNowPrompts(t *testing.T) {
	s := setupStore(t)
	sid := setupQueueSession(t, s)

	a := &PromptQueueItem{SessionID: sid, Content: "first"}
	b := &PromptQueueItem{SessionID: sid, Content: "second"}
	if err := s.EnqueuePrompt(a); err != nil {
		t.Fatal(err)
	}
	if err := s.EnqueuePrompt(b); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkPromptInjectNow(sid, b.ID); err != nil {
		t.Fatal(err)
	}

	taken, err := s.TakeInjectNowPrompts(sid)
	if err != nil {
		t.Fatal(err)
	}
	if len(taken) != 1 || taken[0].ID != b.ID || !taken[0].InjectNow {
		t.Fatalf("expected only the marked item, got %+v", taken)
	}

	// The unmarked item stays queued; nothing else is taken.
	remaining, err := s.ListPromptQueue(sid)
	if err != nil {
		t.Fatal(err)
	}
	if len(remaining) != 1 || remaining[0].ID != a.ID {
		t.Fatalf("expected only unmarked item to remain, got %+v", remaining)
	}
	taken2, err := s.TakeInjectNowPrompts(sid)
	if err != nil {
		t.Fatal(err)
	}
	if len(taken2) != 0 {
		t.Fatalf("expected empty second take, got %+v", taken2)
	}
}

func TestMarkPromptInjectNow_MissingItem(t *testing.T) {
	s := setupStore(t)
	sid := setupQueueSession(t, s)
	if err := s.MarkPromptInjectNow(sid, NewPromptQueueID()); err != sql.ErrNoRows {
		t.Fatalf("expected sql.ErrNoRows, got %v", err)
	}
}

func TestPeekPromptFIFOPrefersInjectNow(t *testing.T) {
	s := setupStore(t)
	sid := setupQueueSession(t, s)

	a := &PromptQueueItem{SessionID: sid, Content: "first"}
	b := &PromptQueueItem{SessionID: sid, Content: "second"}
	if err := s.EnqueuePrompt(a); err != nil {
		t.Fatal(err)
	}
	if err := s.EnqueuePrompt(b); err != nil {
		t.Fatal(err)
	}

	// Unmarked: strict FIFO.
	peek, err := s.PeekPromptFIFO(sid)
	if err != nil || peek == nil || peek.ID != a.ID {
		t.Fatalf("expected FIFO head %v, got %+v (err=%v)", a.ID, peek, err)
	}

	// Marked item jumps the line.
	if err := s.MarkPromptInjectNow(sid, b.ID); err != nil {
		t.Fatal(err)
	}
	peek, err = s.PeekPromptFIFO(sid)
	if err != nil || peek == nil || peek.ID != b.ID {
		t.Fatalf("expected marked item %v to jump the line, got %+v (err=%v)", b.ID, peek, err)
	}
}

func TestCreateUserMessage_FilesThenText(t *testing.T) {
	s := setupStore(t)
	sid := setupQueueSession(t, s)

	payload := base64.StdEncoding.EncodeToString([]byte("img-bytes"))
	mwp, err := s.CreateUserMessage(sid, "build", "hello", []FilePartData{
		{FileName: "a.png", MediaType: "image/png", Data: payload},
	})
	if err != nil {
		t.Fatal(err)
	}
	if mwp.Info.Role != RoleUser || mwp.Info.Agent != "build" {
		t.Fatalf("unexpected message info: %+v", mwp.Info)
	}
	if len(mwp.Parts) != 2 {
		t.Fatalf("expected 2 parts (file + text), got %d", len(mwp.Parts))
	}
	if mwp.Parts[0].Type != PartFile || mwp.Parts[1].Type != PartText {
		t.Fatalf("expected file part before text part, got %v, %v", mwp.Parts[0].Type, mwp.Parts[1].Type)
	}
	var fd FilePartData
	if err := json.Unmarshal(mwp.Parts[0].Data, &fd); err != nil {
		t.Fatal(err)
	}
	if fd.Size != len("img-bytes") {
		t.Fatalf("expected derived size %d, got %d", len("img-bytes"), fd.Size)
	}

	// Persisted parts must match the returned layout.
	stored, err := s.GetMessages(sid, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != 1 || len(stored[0].Parts) != 2 {
		t.Fatalf("expected 1 message with 2 parts in store, got %+v", stored)
	}
}

func TestCreateUserMessage_EmptyContentWithFilesOmitsTextPart(t *testing.T) {
	s := setupStore(t)
	sid := setupQueueSession(t, s)

	mwp, err := s.CreateUserMessage(sid, "build", "  ", []FilePartData{
		{FileName: "a.png", MediaType: "image/png", Data: "aW1n"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(mwp.Parts) != 1 || mwp.Parts[0].Type != PartFile {
		t.Fatalf("expected only the file part, got %+v", mwp.Parts)
	}
}

func TestCreateUserMessage_TextOnly(t *testing.T) {
	s := setupStore(t)
	sid := setupQueueSession(t, s)

	mwp, err := s.CreateUserMessage(sid, "build", "hello", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(mwp.Parts) != 1 || mwp.Parts[0].Type != PartText {
		t.Fatalf("expected only the text part, got %+v", mwp.Parts)
	}
	var td TextPartData
	if err := json.Unmarshal(mwp.Parts[0].Data, &td); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal([]byte(td.Text), []byte("hello")) {
		t.Fatalf("unexpected text %q", td.Text)
	}
}
