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
	tool := NewNotebookTool(store, nil)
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
	if res.Output == "" || !contains(res.Output, "已保存") {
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
	tool := NewNotebookTool(store, nil)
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

	tool := NewNotebookTool(note.NewStore(database), nil)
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
	tool := NewNotebookTool(store, nil)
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
	tool := NewNotebookTool(store, nil)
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
	tool := NewNotebookTool(store, nil)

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

	tool := NewNotebookTool(note.NewStore(database), nil)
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
	tool := NewNotebookTool(store, nil)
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

	// List all (using list action)
	listArgs, _ := json.Marshal(map[string]string{
		"action": "list",
	})
	listRes, err := tool.Execute(context.Background(), listArgs, tctx)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(listRes.Output, "3 条笔记") {
		t.Fatalf("expected 3 notes: %s", listRes.Output)
	}
	if !contains(listRes.Output, "id:") {
		t.Fatalf("expected id in output: %s", listRes.Output)
	}

	// Search with keyword (hybrid: FTS5 + vector)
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

	tool := NewNotebookTool(note.NewStore(database), nil)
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

	tool := NewNotebookTool(note.NewStore(database), nil)
	args, _ := json.Marshal(map[string]string{
		"action": "invalid",
	})
	res, err := tool.Execute(context.Background(), args, Context{})
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res.Output, "须为 create") || !contains(res.Output, "update") {
		t.Fatalf("expected action error: %s", res.Output)
	}
}

// --- Update tests ---

func TestNotebook_Update(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	store := note.NewStore(database)
	tool := NewNotebookTool(store, nil)
	tctx := Context{SessionDir: dir, ProjectDir: dir}

	// Create a note first
	args, _ := json.Marshal(map[string]string{
		"category": "architecture",
		"topic":    "测试更新",
		"content":  "原始内容。",
	})
	res, err := tool.Execute(context.Background(), args, tctx)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res.Output, "已保存") {
		t.Fatalf("expected saved: %s", res.Output)
	}

	notes, _ := store.List(dir)
	if len(notes) != 1 {
		t.Fatalf("expected 1 note, got %d", len(notes))
	}
	noteID := notes[0].ID

	// Update the note content
	updateArgs, _ := json.Marshal(map[string]string{
		"action":  "update",
		"id":      noteID,
		"content": "更新后的内容。",
	})
	updateRes, err := tool.Execute(context.Background(), updateArgs, tctx)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(updateRes.Output, "已更新笔记") {
		t.Fatalf("expected updated message: %s", updateRes.Output)
	}

	updated, _ := store.Get(noteID)
	if updated == nil {
		t.Fatal("note not found after update")
	}
	if !contains(updated.Content, "更新后的内容") {
		t.Fatalf("expected updated content: %s", updated.Content)
	}
}

func TestNotebook_Update_WithTitle(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	store := note.NewStore(database)
	tool := NewNotebookTool(store, nil)
	tctx := Context{SessionDir: dir, ProjectDir: dir}

	// Create a note
	args, _ := json.Marshal(map[string]string{
		"category": "flow",
		"topic":    "标题更新测试",
		"content":  "原始。",
	})
	tool.Execute(context.Background(), args, tctx)
	notes, _ := store.List(dir)
	noteID := notes[0].ID

	// Update with new title
	updateArgs, _ := json.Marshal(map[string]string{
		"action":  "update",
		"id":      noteID,
		"title":   "新标题",
		"content": "新内容。",
	})
	updateRes, err := tool.Execute(context.Background(), updateArgs, tctx)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(updateRes.Output, "新标题") {
		t.Fatalf("expected new title in output: %s", updateRes.Output)
	}

	updated, _ := store.Get(noteID)
	if updated.Title != "新标题" {
		t.Fatalf("expected title '新标题', got %q", updated.Title)
	}
}

func TestNotebook_Update_NoID(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	tool := NewNotebookTool(note.NewStore(database), nil)
	args, _ := json.Marshal(map[string]string{
		"action":  "update",
		"content": "新内容",
	})
	res, err := tool.Execute(context.Background(), args, Context{})
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res.Output, "id 为必填") {
		t.Fatalf("expected id error: %s", res.Output)
	}
}

func TestNotebook_Update_NoContent(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	tool := NewNotebookTool(note.NewStore(database), nil)
	args, _ := json.Marshal(map[string]string{
		"action": "update",
		"id":     "note_123",
	})
	res, err := tool.Execute(context.Background(), args, Context{})
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res.Output, "content 为必填") {
		t.Fatalf("expected content error: %s", res.Output)
	}
}

func TestNotebook_Update_NotFound(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	tool := NewNotebookTool(note.NewStore(database), nil)
	args, _ := json.Marshal(map[string]string{
		"action":  "update",
		"id":      "note_nonexistent",
		"content": "新内容",
	})
	res, err := tool.Execute(context.Background(), args, Context{ProjectDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res.Output, "未找到") {
		t.Fatalf("expected not found: %s", res.Output)
	}
}

func TestNotebook_Update_RejectsLongContent(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	store := note.NewStore(database)
	tool := NewNotebookTool(store, nil)
	tctx := Context{SessionDir: dir, ProjectDir: dir}

	// Create a note
	args, _ := json.Marshal(map[string]string{
		"category": "convention",
		"topic":    "长内容测试",
		"content":  "短内容",
	})
	tool.Execute(context.Background(), args, tctx)
	notes, _ := store.List(dir)
	noteID := notes[0].ID

	long := strings.Repeat("字", maxInsightChars+1)
	updateArgs, _ := json.Marshal(map[string]string{
		"action":  "update",
		"id":      noteID,
		"content": long,
	})
	res, err := tool.Execute(context.Background(), updateArgs, tctx)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res.Output, "超过") {
		t.Fatalf("expected length error: %s", res.Output)
	}
}

// --- List tests ---

func TestNotebook_List(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	store := note.NewStore(database)
	tool := NewNotebookTool(store, nil)
	tctx := Context{SessionDir: dir, ProjectDir: dir}

	// Create multiple notes
	for _, tc := range []struct {
		Category, Topic, Content string
	}{
		{"architecture", "列表测试A", "内容A"},
		{"flow", "列表测试B", "内容B"},
	} {
		args, _ := json.Marshal(tc)
		tool.Execute(context.Background(), args, tctx)
	}

	// List all
	listArgs, _ := json.Marshal(map[string]string{
		"action": "list",
	})
	res, err := tool.Execute(context.Background(), listArgs, tctx)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res.Output, "2 条笔记") {
		t.Fatalf("expected 2 notes: %s", res.Output)
	}
	if !contains(res.Output, "列表测试A") || !contains(res.Output, "列表测试B") {
		t.Fatalf("expected both notes in output: %s", res.Output)
	}
}

func TestNotebook_List_Empty(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	tool := NewNotebookTool(note.NewStore(database), nil)
	listArgs, _ := json.Marshal(map[string]string{
		"action": "list",
	})
	res, err := tool.Execute(context.Background(), listArgs, Context{ProjectDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res.Output, "暂无笔记") {
		t.Fatalf("expected empty message: %s", res.Output)
	}
}

func TestNotebook_List_WithMax(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	store := note.NewStore(database)
	tool := NewNotebookTool(store, nil)
	tctx := Context{SessionDir: dir, ProjectDir: dir}

	// Create 3 notes
	for _, tc := range []struct {
		Category, Topic, Content string
	}{
		{"architecture", "限数测试1", "内容1"},
		{"flow", "限数测试2", "内容2"},
		{"convention", "限数测试3", "内容3"},
	} {
		args, _ := json.Marshal(tc)
		tool.Execute(context.Background(), args, tctx)
	}

	// List with max=2
	listArgs, _ := json.Marshal(map[string]any{
		"action": "list",
		"max":    2,
	})
	res, err := tool.Execute(context.Background(), listArgs, tctx)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res.Output, "3 条笔记") || !contains(res.Output, "显示前 2 条") {
		t.Fatalf("expected 3 total / 2 shown: %s", res.Output)
	}
}

// --- TodoList tests ---

func TestNotebook_TodoList_Create(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	store := note.NewStore(database)
	tool := NewNotebookTool(store, nil)
	tctx := Context{SessionDir: dir, ProjectDir: dir, SessionID: "ses_todo"}

	args, _ := json.Marshal(map[string]string{
		"source":  "todolist",
		"topic":   "实现 notebook todolist",
		"content": "- 添加 source 参数\n- 添加 todolistQueryKey\n- 添加 ListBySource",
	})
	res, err := tool.Execute(context.Background(), args, tctx)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res.Output, "已保存") || !contains(res.Output, "实现 notebook todolist") {
		t.Fatalf("unexpected output: %s", res.Output)
	}

	// Verify source is todolist
	notes, _ := store.List(dir)
	if len(notes) != 1 {
		t.Fatalf("expected 1 note, got %d", len(notes))
	}
	if notes[0].Source != note.SourceTodoList {
		t.Fatalf("expected source %q, got %q", note.SourceTodoList, notes[0].Source)
	}
	if notes[0].Title != "实现 notebook todolist" {
		t.Fatalf("expected title '实现 notebook todolist', got %q", notes[0].Title)
	}
}

func TestNotebook_TodoList_Upsert(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	store := note.NewStore(database)
	tool := NewNotebookTool(store, nil)
	tctx := Context{SessionDir: dir, ProjectDir: dir}

	// Create
	args1, _ := json.Marshal(map[string]string{
		"source":  "todolist",
		"topic":   "任务A",
		"content": "进度 50%",
	})
	tool.Execute(context.Background(), args1, tctx)

	// Upsert with same topic
	args2, _ := json.Marshal(map[string]string{
		"source":  "todolist",
		"topic":   "任务A",
		"content": "进度 100%",
	})
	res, err := tool.Execute(context.Background(), args2, tctx)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res.Output, "已更新") {
		t.Fatalf("expected update message: %s", res.Output)
	}

	// Should still be only 1 note
	notes, _ := store.List(dir)
	if len(notes) != 1 {
		t.Fatalf("expected 1 note after upsert, got %d", len(notes))
	}
}

func TestNotebook_TodoList_NoCategoryRequired(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	tool := NewNotebookTool(note.NewStore(database), nil)
	// todolist without category should work
	args, _ := json.Marshal(map[string]string{
		"source":  "todolist",
		"topic":   "无类别任务",
		"content": "测试无需 category",
	})
	res, err := tool.Execute(context.Background(), args, Context{ProjectDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res.Output, "已保存") {
		t.Fatalf("expected saved: %s", res.Output)
	}
}

func TestNotebook_TodoList_MissingTopic(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	tool := NewNotebookTool(note.NewStore(database), nil)
	args, _ := json.Marshal(map[string]string{
		"source":  "todolist",
		"content": "缺少 topic",
	})
	res, err := tool.Execute(context.Background(), args, Context{ProjectDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res.Output, "必填") {
		t.Fatalf("expected required error: %s", res.Output)
	}
}

func TestNotebook_List_TodoListFiltered(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	store := note.NewStore(database)
	tool := NewNotebookTool(store, nil)
	tctx := Context{SessionDir: dir, ProjectDir: dir}

	// Create 1 insight + 1 todolist
	tool.Execute(context.Background(), mustJSON(map[string]string{
		"category": "architecture",
		"topic":    "架构测试",
		"content":  "测试内容",
	}), tctx)
	tool.Execute(context.Background(), mustJSON(map[string]string{
		"source":  "todolist",
		"topic":   "任务进度",
		"content": "进行中",
	}), tctx)

	// List all
	listAll, _ := tool.Execute(context.Background(), mustJSON(map[string]string{
		"action": "list",
	}), tctx)
	if !contains(listAll.Output, "2 条笔记") {
		t.Fatalf("expected 2 total: %s", listAll.Output)
	}

	// List only todolist
	listTodo, _ := tool.Execute(context.Background(), mustJSON(map[string]string{
		"action": "list",
		"source": "todolist",
	}), tctx)
	if !contains(listTodo.Output, "1 条笔记") || !contains(listTodo.Output, "任务进度") {
		t.Fatalf("expected 1 todolist note: %s", listTodo.Output)
	}
	// Should NOT contain the insight note
	if contains(listTodo.Output, "架构") {
		t.Fatalf("todolist list should not contain insight note: %s", listTodo.Output)
	}
}
