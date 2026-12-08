package session

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/db"
)

func setupProgressTest(t *testing.T) *Store {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	return NewStore(database)
}

func TestProgressSummaryText(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"", "", false},
		{"   ", "", false},
		{"[auto] 任务未完成（error）", "", false},
		{"[handoff] 上一轮做了什么", "", false},
		{ProgressSummaryPrefix + "[重构] 已完成 A，下一步 B", "[重构] 已完成 A，下一步 B", true},
		{ProgressSummaryPrefix, "", false},
		{"旧版无前缀的进度", "", false},
		{"已完成所有改动，go build 通过。", "", false},
	}
	for _, c := range cases {
		got, ok := ProgressSummaryText(c.in)
		if ok != c.ok || got != c.want {
			t.Fatalf("ProgressSummaryText(%q) = (%q,%v), want (%q,%v)", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestUpdateTaskSummaryMissingSession(t *testing.T) {
	store := setupProgressTest(t)
	err := store.UpdateTaskSummary("ses_missing", "x")
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected not-found error, got %v", err)
	}
}

func TestSessionItem_AddIsIdempotentWhileOpen(t *testing.T) {
	store := setupProgressTest(t)
	createItemSession(t, store, "ses_a", "/proj", "build")

	first, err := store.AddSessionItem("ses_a", ItemKindTodo, "写测试")
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.AddSessionItem("ses_a", ItemKindTodo, "写测试")
	if err == nil || second == nil {
		t.Fatalf("expected ErrItemAlreadyOpen with existing item, got item=%+v err=%v", second, err)
	}
	if second.ID != first.ID {
		t.Fatalf("expected same item id %s, got %s", first.ID, second.ID)
	}

	items, err := store.ListSessionItems("ses_a", ItemKindTodo, ItemStatusOpen)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("expected 1 stored item, got %d: %+v", len(items), items)
	}

	// Once closed, the same content may be recorded again as a new item.
	if err := store.SetSessionItemStatus(first.ID, ItemStatusDone); err != nil {
		t.Fatal(err)
	}
	third, err := store.AddSessionItem("ses_a", ItemKindTodo, "写测试")
	if err != nil {
		t.Fatalf("expected a new item after the previous one closed, got %v", err)
	}
	if third.ID == first.ID {
		t.Fatal("expected a new item id after closing the previous one")
	}
}

func TestSessionItem_ListDirItemsFilters(t *testing.T) {
	store := setupProgressTest(t)
	createItemSession(t, store, "ses_a", "/proj", "build")
	createItemSession(t, store, "ses_b", "/proj", "build")
	createItemSession(t, store, "ses_c", "/other", "build")

	open, err := store.AddSessionItem("ses_a", ItemKindTodo, "未完成")
	if err != nil {
		t.Fatal(err)
	}
	done, err := store.AddSessionItem("ses_b", ItemKindIssue, "已修复")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetSessionItemStatus(done.ID, ItemStatusDone); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddSessionItem("ses_c", ItemKindTodo, "别的目录"); err != nil {
		t.Fatal(err)
	}

	openItems, err := store.ListDirItems("/proj", "", ItemStatusOpen, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(openItems) != 1 || openItems[0].ID != open.ID {
		t.Fatalf("unexpected open items: %+v", openItems)
	}
	if openItems[0].SessionTitle == "" {
		t.Fatal("expected session title to be joined in")
	}

	doneItems, err := store.ListDirItems("/proj", ItemKindIssue, ItemStatusDone, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(doneItems) != 1 || doneItems[0].ID != done.ID {
		t.Fatalf("unexpected done items: %+v", doneItems)
	}
}
