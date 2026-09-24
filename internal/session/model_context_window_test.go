package session

import (
	"path/filepath"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/db"
)

func TestModelPreferenceContextWindowOverride(t *testing.T) {
	database, err := db.OpenGlobal(filepath.Join(t.TempDir(), "pref.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	pref := &ModelPreference{
		ID:                  "local/qwen",
		Enabled:             true,
		ProviderID:          "openrouter",
		DisplayName:         "Qwen",
		ContextWindowTokens: 256_000,
	}
	if err := SetModelPreference(database, pref); err != nil {
		t.Fatal(err)
	}
	got, ok, err := GetModelPreference(database, "local/qwen")
	if err != nil || !ok {
		t.Fatalf("get pref: ok=%v err=%v", ok, err)
	}
	if got.ContextWindowTokens != 256_000 {
		t.Fatalf("context window = %d", got.ContextWindowTokens)
	}

	cap := &ModelCapability{
		ModelID:               "local/qwen",
		SupportsImages:        false,
		ContextWindowTokens:   131_072,
		ContextWindowSource:   "provider",
		ContextWindowProbedAt: 1_700_000_000_000,
	}
	if err := SetModelCapability(database, cap); err != nil {
		t.Fatal(err)
	}
	cgot, ok, err := GetModelCapability(database, "local/qwen")
	if err != nil || !ok {
		t.Fatalf("get capability: ok=%v err=%v", ok, err)
	}
	if cgot.ContextWindowTokens != 131_072 || cgot.ContextWindowSource != "provider" {
		t.Fatalf("capability = %+v", cgot)
	}
}

func TestCompactionEventObservabilityFields(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "cmp.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	store := NewStore(database)
	dir := t.TempDir()
	sess := &Session{
		ID:        NewSessionID(),
		ProjectID: "p",
		Directory: dir,
		Title:     "t",
	}
	if err := store.Create(sess); err != nil {
		t.Fatal(err)
	}
	ev := &CompactionEvent{
		SessionID:           sess.ID,
		Reason:              "tool-compression",
		TokensBefore:        1000,
		TokensAfter:         700,
		MessagesBefore:      10,
		MessagesAfter:       10,
		Tier:                1,
		ContextWindowTokens: 128_000,
		ContextWindowSource: "catalog",
		CacheReset:          false,
		StablePrefixTokens:  400,
		PrefixHash:          "abcd1234",
		CompactionEpoch:     2,
	}
	if err := store.RecordCompactionEvent(ev); err != nil {
		t.Fatal(err)
	}
	list, err := store.ListCompactionEvents(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("events=%d", len(list))
	}
	got := list[0]
	if got.Tier != 1 || got.ContextWindowTokens != 128_000 || got.PrefixHash != "abcd1234" || got.CacheReset {
		t.Fatalf("unexpected event: %+v", got)
	}
}
