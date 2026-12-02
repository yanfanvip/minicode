package session

import (
	"path/filepath"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/db"
)

func setupItemTest(t *testing.T) *Store {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	return NewStore(database)
}

func createItemSession(t *testing.T, store *Store, id, directory, sessionType string) {
	t.Helper()
	sess := &Session{
		ID:          SessionID(id),
		Directory:   directory,
		Title:       "title-" + id,
		SessionType: sessionType,
	}
	if err := store.Create(sess); err != nil {
		t.Fatal(err)
	}
}

func TestSessionItem_AddAndList(t *testing.T) {
	store := setupItemTest(t)
	createItemSession(t, store, "ses_a", "/proj", "build")

	item, err := store.AddSessionItem("ses_a", ItemKindIssue, "发现 SSE 断流")
	if err != nil {
		t.Fatal(err)
	}
	if item.ID == "" || item.Status != ItemStatusOpen {
		t.Fatalf("unexpected item: %+v", item)
	}
	if _, err := store.AddSessionItem("ses_a", "bug", "x"); err == nil {
		t.Fatal("expected invalid kind error")
	}

	items, err := store.ListSessionItems("ses_a", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Content != "发现 SSE 断流" {
		t.Fatalf("unexpected items: %+v", items)
	}
}

func TestSessionItem_StatusToggle(t *testing.T) {
	store := setupItemTest(t)
	createItemSession(t, store, "ses_a", "/proj", "build")

	item, err := store.AddSessionItem("ses_a", ItemKindTodo, "补测试")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetSessionItemStatus(item.ID, ItemStatusDone); err != nil {
		t.Fatal(err)
	}
	open, err := store.ListSessionItems("ses_a", "", ItemStatusOpen)
	if err != nil {
		t.Fatal(err)
	}
	if len(open) != 0 {
		t.Fatalf("expected no open items, got %+v", open)
	}
	done, err := store.ListSessionItems("ses_a", "", ItemStatusDone)
	if err != nil {
		t.Fatal(err)
	}
	if len(done) != 1 {
		t.Fatalf("expected 1 done item, got %+v", done)
	}
	if err := store.SetSessionItemStatus("itm_missing", ItemStatusDone); err == nil {
		t.Fatal("expected not-found error")
	}
	if err := store.SetSessionItemStatus(item.ID, "archived"); err == nil {
		t.Fatal("expected invalid status error")
	}
}

func TestSessionItem_ListOpenItemsAcrossSessions(t *testing.T) {
	store := setupItemTest(t)
	createItemSession(t, store, "ses_cur", "/proj", "build")
	createItemSession(t, store, "ses_old", "/proj", "build")
	createItemSession(t, store, "ses_sys", "/proj", "note")
	createItemSession(t, store, "ses_other", "/other", "build")

	mustAdd := func(sid SessionID, kind, content string) *SessionItem {
		it, err := store.AddSessionItem(sid, kind, content)
		if err != nil {
			t.Fatal(err)
		}
		return it
	}
	mustAdd("ses_cur", ItemKindTodo, "当前会话未完成项")
	mustAdd("ses_old", ItemKindIssue, "历史会话遗留问题")
	mustAdd("ses_old", ItemKindInfo, "关键信息")
	mustAdd("ses_sys", ItemKindTodo, "系统会话的项")
	mustAdd("ses_other", ItemKindTodo, "别的目录的项")
	done := mustAdd("ses_old", ItemKindTodo, "已完成的项")
	if err := store.SetSessionItemStatus(done.ID, ItemStatusDone); err != nil {
		t.Fatal(err)
	}

	items, err := store.ListOpenItems("/proj", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 {
		t.Fatalf("expected 3 open items, got %d: %+v", len(items), items)
	}
	got := map[string]string{}
	for _, it := range items {
		got[it.Content] = it.SessionTitle
	}
	if _, ok := got["当前会话未完成项"]; !ok {
		t.Fatalf("missing current-session item: %+v", items)
	}
	if _, ok := got["历史会话遗留问题"]; !ok {
		t.Fatalf("missing cross-session item: %+v", items)
	}
	if _, ok := got["关键信息"]; !ok {
		t.Fatalf("missing info item: %+v", items)
	}
	if got["历史会话遗留问题"] != "title-ses_old" {
		t.Fatalf("expected session title, got %q", got["历史会话遗留问题"])
	}
}

func TestSessionItem_DeleteSessionRemovesItems(t *testing.T) {
	store := setupItemTest(t)
	createItemSession(t, store, "ses_a", "/proj", "build")

	item, err := store.AddSessionItem("ses_a", ItemKindTodo, "孤儿检查")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Delete("ses_a"); err != nil {
		t.Fatal(err)
	}
	items, err := store.ListSessionItems("ses_a", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Fatalf("expected items removed with session, got %+v", items)
	}
	if err := store.SetSessionItemStatus(item.ID, ItemStatusDone); err == nil {
		t.Fatal("expected not-found error for deleted item")
	}
}
