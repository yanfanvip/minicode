package tool

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/note"
)

func TestNotebook_CreateAndUpdate(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	store := note.NewStore(database)
	tool := NewNotebookTool(store)
	tctx := Context{SessionDir: dir, ProjectDir: dir, SessionID: "ses_test"}

	args, _ := json.Marshal(map[string]string{
		"category": "architecture",
		"topic":    "Agent 分层",
		"content":  "L0 定向 + AGENT.md；L1 Agentic Memory。",
	})
	res, err := tool.Execute(context.Background(), args, tctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.Output == "" || !contains(res.Output, ".minicode/notes/") {
		t.Fatalf("unexpected output: %s", res.Output)
	}

	nt, err := store.GetByQuery(dir, insightQueryKey("architecture", "Agent 分层"))
	if err != nil || nt == nil {
		t.Fatalf("note not found: %v", err)
	}
	if nt.Source != note.SourceInsight {
		t.Fatalf("expected insight source, got %q", nt.Source)
	}

	args2, _ := json.Marshal(map[string]string{
		"category": "architecture",
		"topic":    "Agent 分层",
		"content":  "更新：探索顺序统一。",
	})
	res2, err := tool.Execute(context.Background(), args2, tctx)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res2.Output, "更新") {
		t.Fatalf("expected update message: %s", res2.Output)
	}
	updated, _ := store.Get(nt.ID)
	if updated.Version < 1 {
		t.Fatalf("expected version bump, got %d", updated.Version)
	}
}

func TestNotebook_Create_WithAction(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	store := note.NewStore(database)
	tool := NewNotebookTool(store)
	tctx := Context{SessionDir: dir, ProjectDir: dir, SessionID: "ses_test"}

	// Explicit "create" action should work the same as omitting it.
	args, _ := json.Marshal(map[string]string{
		"action":   "create",
		"category": "flow",
		"topic":    "测试显式 action",
		"content":  "显式 create action。",
	})
	res, err := tool.Execute(context.Background(), args, tctx)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res.Output, "已保存") {
		t.Fatalf("expected saved: %s", res.Output)
	}
}

func TestNotebook_RejectsLongContent(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	tool := NewNotebookTool(note.NewStore(database))
	long := strings.Repeat("字", maxInsightChars+1)
	args, _ := json.Marshal(map[string]string{
		"category": "flow",
		"topic":    "测试",
		"content":  long,
	})
	res, err := tool.Execute(context.Background(), args, Context{ProjectDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res.Output, "超过") {
		t.Fatalf("expected length error: %s", res.Output)
	}
}

func TestInsightSlug(t *testing.T) {
	got := insightSlug("KV Cache 分层")
	if !strings.HasPrefix(got, "kv-cache-") || len(got) < 10 {
		t.Fatalf("slug: %q", got)
	}
}

func TestInsightSlug_ChineseDistinct(t *testing.T) {
	a := insightSlug("探索流程")
	b := insightSlug("冲突裁决")
	if a == b {
		t.Fatalf("pure Chinese topics should not collide: %q", a)
	}
	if !strings.HasPrefix(a, "h") {
		t.Fatalf("expected hash prefix for pure Chinese: %q", a)
	}
}

func TestInsightSlug_MixedTopicsDistinct(t *testing.T) {
	a := insightSlug("Agent 分层")
	b := insightSlug("Agent 缓存")
	if a == b {
		t.Fatalf("mixed topics should not collide: %q", a)
	}
}

func TestNormalizeInsightContent_Bullets(t *testing.T) {
	out := normalizeInsightContent("第一点\n第二点")
	if !contains(out, "- 第一点") || !contains(out, "- 第二点") {
		t.Fatalf("unexpected: %q", out)
	}
}

func TestNotebook_SavesToDatabase(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	store := note.NewStore(database)
	tool := NewNotebookTool(store)
	args, _ := json.Marshal(map[string]string{
		"category": "convention",
		"topic":    "冲突裁决",
		"content":  "文档与代码冲突以 callgraph + read 源码为准。",
	})
	_, err = tool.Execute(context.Background(), args, Context{ProjectDir: dir})
	if err != nil {
		t.Fatal(err)
	}

	notes, _ := store.List(dir)
	if len(notes) != 1 {
		t.Fatalf("expected 1 note, got %d", len(notes))
	}
	if notes[0].Source != note.SourceInsight {
		t.Fatalf("expected insight source, got %q", notes[0].Source)
	}
}

// --- Delete tests (migrated from notebook_manage_test.go) ---

func TestNotebook_Delete(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	store := note.NewStore(database)
	tool := NewNotebookTool(store)
	tctx := Context{SessionDir: dir, ProjectDir: dir}

	// Create a note first
	args, _ := json.Marshal(map[string]string{
		"category": "architecture",
		"topic":    "测试删除",
		"content":  "待删除的笔记。",
	})
	res, err := tool.Execute(context.Background(), args, tctx)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res.Output, "已保存") {
		t.Fatalf("expected saved: %s", res.Output)
	}

	// Get the note ID
	notes, _ := store.List(dir)
	if len(notes) != 1 {
		t.Fatalf("expected 1 note, got %d", len(notes))
	}
	noteID := notes[0].ID

	// Delete via notebook tool
	delArgs, _ := json.Marshal(map[string]string{
		"action": "delete",
		"id":     noteID,
	})
	delRes, err := tool.Execute(context.Background(), delArgs, tctx)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(delRes.Output, "已删除") {
		t.Fatalf("expected deleted message: %s", delRes.Output)
	}

	// Verify deletion
	gone, _ := store.Get(noteID)
	if gone != nil {
		t.Fatalf("note should have been deleted")
	}
}

func TestNotebook_Delete_NotFound(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	store := note.NewStore(database)
	tool := NewNotebookTool(store)

	delArgs, _ := json.Marshal(map[string]string{
		"action": "delete",
		"id":     "nonexistent_id",
	})
	delRes, err := tool.Execute(context.Background(), delArgs, Context{SessionDir: dir, ProjectDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if !contains(delRes.Output, "未找到") {
		t.Fatalf("expected not found message: %s", delRes.Output)
	}
}

func TestNotebook_Delete_NoID(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	tool := NewNotebookTool(note.NewStore(database))
	args, _ := json.Marshal(map[string]string{
		"action": "delete",
	})
	res, err := tool.Execute(context.Background(), args, Context{})
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res.Output, "必填") {
		t.Fatalf("expected required error: %s", res.Output)
	}
}

// --- Search tests (migrated from notebook_manage_test.go) ---

func TestNotebook_Search(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	store := note.NewStore(database)
	tool := NewNotebookTool(store)
	tctx := Context{SessionDir: dir, ProjectDir: dir}

	// Create some notes
	for _, tc := range []struct {
		Category, Topic, Content string
	}{
		{"architecture", "Agent 分层", "L0 定向"},
		{"flow", "探索流程", "统一探索顺序"},
		{"convention", "冲突裁决", "callgraph 为准"},
	} {
		args, _ := json.Marshal(tc)
		tool.Execute(context.Background(), args, tctx)
	}

	// Search all
	searchArgs, _ := json.Marshal(map[string]string{
		"action": "search",
	})
	searchRes, err := tool.Execute(context.Background(), searchArgs, tctx)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(searchRes.Output, "3 条笔记") {
		t.Fatalf("expected 3 notes: %s", searchRes.Output)
	}
	if !contains(searchRes.Output, "id:") {
		t.Fatalf("expected id in output: %s", searchRes.Output)
	}

	// Search with keyword (FTS)
	searchArgs2, _ := json.Marshal(map[string]string{
		"action":  "search",
		"keyword": "Agent",
	})
	searchRes2, err := tool.Execute(context.Background(), searchArgs2, tctx)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(searchRes2.Output, "1 条笔记") {
		t.Fatalf("expected 1 note for Agent keyword: %s", searchRes2.Output)
	}
	if !contains(searchRes2.Output, "Agent 分层") {
		t.Fatalf("expected Agent 分层 topic: %s", searchRes2.Output)
	}
}

func TestNotebook_Search_Empty(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	tool := NewNotebookTool(note.NewStore(database))
	args, _ := json.Marshal(map[string]string{
		"action":  "search",
		"keyword": "nonexistent",
	})
	res, err := tool.Execute(context.Background(), args, Context{ProjectDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res.Output, "未找到") {
		t.Fatalf("expected not found: %s", res.Output)
	}
}

func TestNotebook_InvalidAction(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	tool := NewNotebookTool(note.NewStore(database))
	args, _ := json.Marshal(map[string]string{
		"action": "invalid",
	})
	res, err := tool.Execute(context.Background(), args, Context{})
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res.Output, "须为 create") {
		t.Fatalf("expected action error: %s", res.Output)
	}
}
