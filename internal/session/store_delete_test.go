package session

import (
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/id"
)

func TestDeleteMessagesFrom_RemovesAnchorAndAfter(t *testing.T) {
	s := setupStore(t)
	sid, ids := seedSession(t, s, 5)

	// Delete from the 3rd message onward.
	if err := s.DeleteMessagesFrom(sid, ids[2]); err != nil {
		t.Fatal(err)
	}

	msgs, err := s.GetMessages(sid, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 {
		t.Fatalf("expected 2 surviving messages, got %d", len(msgs))
	}
	for _, m := range msgs {
		if m.Info.ID == ids[2] || m.Info.ID == ids[3] || m.Info.ID == ids[4] {
			t.Fatalf("message %s should have been deleted", m.Info.ID)
		}
	}
}

func TestDeleteMessagesFrom_RemovesParts(t *testing.T) {
	s := setupStore(t)
	sid, ids := seedSession(t, s, 2)

	part := &Part{
		ID:        PartID(id.NewPartID()),
		MessageID: ids[1],
		SessionID: sid,
		Type:      PartText,
		Data:      []byte(`{"text":"hello"}`),
		CreatedAt: 1,
		UpdatedAt: 1,
	}
	if err := s.CreatePart(part); err != nil {
		t.Fatal(err)
	}

	if err := s.DeleteMessagesFrom(sid, ids[1]); err != nil {
		t.Fatal(err)
	}

	parts, err := s.GetParts(ids[1])
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 0 {
		t.Fatalf("expected parts cascaded away, got %d", len(parts))
	}
}

func TestDeleteMessagesFrom_KeepsEarlierMessages(t *testing.T) {
	s := setupStore(t)
	sid, ids := seedSession(t, s, 4)

	// Deleting from the last message must not touch earlier ones.
	if err := s.DeleteMessagesFrom(sid, ids[3]); err != nil {
		t.Fatal(err)
	}

	msgs, err := s.GetMessages(sid, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 3 {
		t.Fatalf("expected 3 messages, got %d", len(msgs))
	}
	for i, m := range msgs {
		if m.Info.ID != ids[i] {
			t.Fatalf("message %d = %s, want %s", i, m.Info.ID, ids[i])
		}
	}
}
