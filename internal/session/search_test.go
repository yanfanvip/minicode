package session

import (
	"encoding/json"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/id"
)

// TestSearchMessagesFullText_FindsStoredText guards against a regression
// where the query extracted json_extract(p.data, '$.text') while
// CreatePart/UpdatePart store the WHOLE Part struct in the data column (text
// actually nested at $.data.text) — that mismatch made every search return
// zero rows, unconditionally, no matter what was in the session.
func TestSearchMessagesFullText_FindsStoredText(t *testing.T) {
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
		Role:      RoleUser,
		CreatedAt: Now(),
	}
	if err := store.CreateMessage(msg); err != nil {
		t.Fatal(err)
	}

	textData, _ := json.Marshal(TextPartData{Text: "please refactor the payment gateway module"})
	part := &Part{
		ID:        PartID(id.NewPartID()),
		MessageID: msg.ID,
		SessionID: sess.ID,
		Type:      PartText,
		Data:      textData,
		CreatedAt: Now(),
		UpdatedAt: Now(),
	}
	if err := store.CreatePart(part); err != nil {
		t.Fatal(err)
	}

	results, err := store.SearchMessagesFullText(sess.Directory, "payment gateway", "", 10)
	if err != nil {
		t.Fatalf("search failed: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}
	if results[0].MessageID != msg.ID {
		t.Fatalf("expected message %q, got %q", msg.ID, results[0].MessageID)
	}
	if results[0].Text != "please refactor the payment gateway module" {
		t.Fatalf("expected extracted text to be populated, got %q", results[0].Text)
	}

	// A non-matching query must return no results, not everything.
	noResults, err := store.SearchMessagesFullText(sess.Directory, "nonexistent phrase xyz", "", 10)
	if err != nil {
		t.Fatalf("search failed: %v", err)
	}
	if len(noResults) != 0 {
		t.Fatalf("expected 0 results for non-matching query, got %d", len(noResults))
	}
}
