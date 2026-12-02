package agent

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

func setupItemRefTest(t *testing.T) (*LoopRunner, session.SessionID, string) {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	store := session.NewStore(database)
	sid := session.SessionID("ses_test")
	if err := store.Create(&session.Session{
		ID:        sid,
		ProjectID: "/proj",
		Directory: "/proj",
		Title:     "t",
	}); err != nil {
		t.Fatal(err)
	}
	return &LoopRunner{Store: store}, sid, "/proj"
}

func TestParseItemUpdates_StripsSideBand(t *testing.T) {
	summary := "## 摘要\n做了 A 和 B。\n\n## Item Updates\n```json\n" +
		`{"new_items":[{"kind":"todo","content":"补测试"}],"resolved_ids":["itm_1"]}` +
		"\n```\n"
	cleaned, updates := parseItemUpdates(summary)
	if strings.Contains(cleaned, itemUpdatesHeader) || strings.Contains(cleaned, "```") {
		t.Fatalf("side band leaked into summary: %q", cleaned)
	}
	if !strings.Contains(cleaned, "做了 A 和 B") {
		t.Fatalf("summary body lost: %q", cleaned)
	}
	if len(updates.NewItems) != 1 || updates.NewItems[0].Kind != "todo" || updates.NewItems[0].Content != "补测试" {
		t.Fatalf("unexpected new items: %+v", updates.NewItems)
	}
	if len(updates.ResolvedIDs) != 1 || updates.ResolvedIDs[0] != "itm_1" {
		t.Fatalf("unexpected resolved ids: %+v", updates.ResolvedIDs)
	}
}

func TestParseItemUpdates_NoSideBand(t *testing.T) {
	summary := "## 摘要\n只有正文。"
	cleaned, updates := parseItemUpdates(summary)
	if cleaned != summary {
		t.Fatalf("summary changed: %q", cleaned)
	}
	if len(updates.NewItems) != 0 || len(updates.ResolvedIDs) != 0 {
		t.Fatalf("unexpected updates: %+v", updates)
	}
}

func TestParseItemUpdates_Normalizes(t *testing.T) {
	// Invalid kind dropped, empty content dropped, overlong content capped,
	// excess entries trimmed.
	long := strings.Repeat("x", 1000)
	summary := "正文\n\n## Item Updates\n```json\n" +
		`{"new_items":[` +
		`{"kind":"bug","content":"无效 kind"},` +
		`{"kind":"issue","content":""},` +
		`{"kind":"info","content":"` + long + `"},` +
		`{"kind":"todo","content":"a"},{"kind":"todo","content":"b"},{"kind":"todo","content":"c"},` +
		`{"kind":"todo","content":"d"},{"kind":"todo","content":"e"},{"kind":"todo","content":"f"},` +
		`{"kind":"todo","content":"g"},{"kind":"todo","content":"h"},{"kind":"todo","content":"i"}` +
		`],"resolved_ids":["itm_a","itm_b","itm_c","itm_d","itm_e","itm_f","itm_g","itm_h","itm_i","itm_j"]}` +
		"\n```"
	_, updates := parseItemUpdates(summary)
	if len(updates.NewItems) != itemExtractMaxItems {
		t.Fatalf("expected %d items, got %d", itemExtractMaxItems, len(updates.NewItems))
	}
	if len(updates.NewItems[0].Content) > itemExtractMaxChars+4 { // +4: truncateText appends "…"
		t.Fatalf("content not capped: %d", len(updates.NewItems[0].Content))
	}
	if updates.NewItems[0].Kind != "info" {
		t.Fatalf("invalid kind not dropped: %+v", updates.NewItems)
	}
	if len(updates.ResolvedIDs) != itemExtractMaxItems {
		t.Fatalf("expected %d resolved ids, got %d", itemExtractMaxItems, len(updates.ResolvedIDs))
	}
}

func TestParseItemUpdates_BadJSON(t *testing.T) {
	summary := "正文\n\n## Item Updates\n```json\n{broken\n```"
	cleaned, updates := parseItemUpdates(summary)
	if strings.Contains(cleaned, itemUpdatesHeader) {
		t.Fatalf("side band not stripped: %q", cleaned)
	}
	if len(updates.NewItems) != 0 {
		t.Fatalf("unexpected items from broken json: %+v", updates)
	}
}

func TestApplyItemUpdates_PersistsAndResolves(t *testing.T) {
	lr, sid, dir := setupItemRefTest(t)
	existing, err := lr.Store.AddSessionItem(sid, session.ItemKindTodo, "旧事项")
	if err != nil {
		t.Fatal(err)
	}
	ref := summaryItemRef{SessionID: sid, WorkDir: dir}
	updates := summaryItemUpdates{
		NewItems:    []summaryNewItem{{Kind: session.ItemKindIssue, Content: "发现泄漏"}},
		ResolvedIDs: []string{existing.ID, "itm_hallucinated"},
	}
	lr.applyItemUpdates(context.Background(), ref, updates,
		map[string]struct{}{existing.ID: {}})

	items, err := lr.Store.ListSessionItems(sid, "", "")
	if err != nil {
		t.Fatal(err)
	}
	// 1 old (done) + 1 new (open).
	if len(items) != 2 {
		t.Fatalf("expected 2 items, got %+v", items)
	}
	open, err := lr.Store.ListSessionItems(sid, "", session.ItemStatusOpen)
	if err != nil {
		t.Fatal(err)
	}
	if len(open) != 1 || open[0].Content != "发现泄漏" {
		t.Fatalf("unexpected open items: %+v", open)
	}
	done, err := lr.Store.ListSessionItems(sid, "", session.ItemStatusDone)
	if err != nil {
		t.Fatal(err)
	}
	if len(done) != 1 || done[0].ID != existing.ID {
		t.Fatalf("existing item not resolved: %+v", done)
	}
}

func TestApplyItemUpdates_EmptyRefNoop(t *testing.T) {
	lr, _, _ := setupItemRefTest(t)
	// Empty SessionID must not touch the store even with updates present.
	lr.applyItemUpdates(context.Background(), summaryItemRef{},
		summaryItemUpdates{NewItems: []summaryNewItem{{Kind: session.ItemKindTodo, Content: "x"}}},
		nil)
}

// TestParseItemUpdates_BacktickInContent 回归：Item Updates JSON 的 content 内
// 嵌三反引号（如代码示例）时，闭合围栏必须取最后一个三反引号——取第一个会把
// JSON 截断、条目静默丢失（与 ParseTasks 末尾剥离语义同类，见 breakdown.go）。
func TestParseItemUpdates_BacktickInContent(t *testing.T) {
	fence := strings.Repeat(string(rune(96)), 3) // 三反引号，避免源码字面围栏
	payload := `{"new_items":[{"kind":"info","content":"示例 ` + fence + `go\ncode\n` + fence + ` 结尾"}],"resolved_ids":[]}`
	summary := "## 摘要\n正文。\n\n## Item Updates\n" + fence + "json\n" + payload + "\n" + fence + "\n"
	_, updates := parseItemUpdates(summary)
	if len(updates.NewItems) != 1 {
		t.Fatalf("content 内嵌三反引号导致条目丢失: %+v", updates)
	}
	if !strings.Contains(updates.NewItems[0].Content, "code") {
		t.Fatalf("content 被截断: %q", updates.NewItems[0].Content)
	}
}
