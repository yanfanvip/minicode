package session

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/id"
)

func setupStore(t *testing.T) *Store {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return NewStore(database)
}

func seedSession(t *testing.T, s *Store, n int) (SessionID, []MessageID) {
	t.Helper()
	sid := SessionID(id.NewSessionID())
	now := time.Now().UnixMilli()
	if err := s.Create(&Session{
		ID: sid, ProjectID: "p", Directory: t.TempDir(), Title: "t",
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	ids := make([]MessageID, 0, n)
	for i := 0; i < n; i++ {
		// Explicit lexicographic ids for stable ordering in tests
		mid := MessageID(fmt.Sprintf("msg_%026d", i))
		msg := &MessageInfo{
			ID: mid, SessionID: sid, Role: RoleUser, CreatedAt: now + int64(i),
		}
		if err := s.CreateMessage(msg); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, mid)
	}
	return sid, ids
}

func TestGetMessagePage_ExactLimit_HasMoreOlderFalse(t *testing.T) {
	s := setupStore(t)
	sid, ids := seedSession(t, s, 5)
	page, err := s.GetMessagePage(sid, "", "", 5)
	if err != nil {
		t.Fatal(err)
	}
	if page.HasMoreOlder {
		t.Fatal("expected hasMoreOlder=false when total==limit")
	}
	if page.HasMoreNewer {
		t.Fatal("expected hasMoreNewer=false on latest page")
	}
	if len(page.Items) != 5 {
		t.Fatalf("got %d items", len(page.Items))
	}
	if page.Items[0].Info.ID != ids[0] || page.Items[4].Info.ID != ids[4] {
		t.Fatal("latest page should be full ascending range")
	}
}

func TestGetMessagePage_LimitPlusOne_HasMoreOlderTrue(t *testing.T) {
	s := setupStore(t)
	sid, ids := seedSession(t, s, 6)
	page, err := s.GetMessagePage(sid, "", "", 5)
	if err != nil {
		t.Fatal(err)
	}
	if !page.HasMoreOlder {
		t.Fatal("expected hasMoreOlder=true")
	}
	if len(page.Items) != 5 {
		t.Fatalf("got %d", len(page.Items))
	}
	if page.Items[0].Info.ID != ids[1] {
		t.Fatalf("latest 5 should start at ids[1], got %s", page.Items[0].Info.ID)
	}
}

func TestGetMessagePage_BeforeAndAfter_RoundTrip(t *testing.T) {
	s := setupStore(t)
	sid, ids := seedSession(t, s, 10)
	older, err := s.GetMessagePage(sid, ids[5], "", 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(older.Items) != 3 || older.Items[0].Info.ID != ids[2] {
		t.Fatalf("older page unexpected: %+v", idsOf(older))
	}
	if !older.HasMoreOlder {
		t.Fatal("ids[0],ids[1] remain")
	}
	newer, err := s.GetMessagePage(sid, "", ids[4], 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(newer.Items) != 3 || newer.Items[0].Info.ID != ids[5] {
		t.Fatalf("newer page unexpected: %+v", idsOf(newer))
	}
	if !newer.HasMoreNewer {
		t.Fatal("ids[8],ids[9] remain after taking 3 from ids[5..]")
	}
}

func TestGetMessagesAround(t *testing.T) {
	s := setupStore(t)
	sid, ids := seedSession(t, s, 10)
	page, err := s.GetMessagesAround(sid, ids[5], 2)
	if err != nil {
		t.Fatal(err)
	}
	want := []MessageID{ids[5], ids[6], ids[7]}
	got := idsOf(page)
	if len(got) != 3 {
		t.Fatalf("got %v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("i=%d want %s got %s", i, want[i], got[i])
		}
	}
	if !page.HasMoreOlder {
		t.Fatal("ids before target remain → hasMoreOlder")
	}
	if !page.HasMoreNewer {
		t.Fatal("ids after newer page remain → hasMoreNewer")
	}
}

func TestGetMessagesAround_Oldest(t *testing.T) {
	s := setupStore(t)
	sid, ids := seedSession(t, s, 5)
	page, err := s.GetMessagesAround(sid, ids[0], 2)
	if err != nil {
		t.Fatal(err)
	}
	if page.HasMoreOlder {
		t.Fatal("oldest target: hasMoreOlder=false")
	}
	if !page.HasMoreNewer {
		t.Fatal("hasMoreNewer should be true")
	}
	if page.Items[0].Info.ID != ids[0] {
		t.Fatal("must include target as first")
	}
	if len(page.Items) != 3 || page.Items[1].Info.ID != ids[1] || page.Items[2].Info.ID != ids[2] {
		t.Fatalf("expected target+2 newer, got %+v", idsOf(page))
	}
}

func idsOf(p *MessagePage) []MessageID {
	out := make([]MessageID, len(p.Items))
	for i, m := range p.Items {
		out[i] = m.Info.ID
	}
	return out
}
