package tool

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

func setupTaskSummaryTest(t *testing.T) (TaskSummaryTool, *session.Store) {
	t.Helper()
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })

	store := session.NewStore(database)
	// Create a session so UpdateTaskSummary has something to update.
	sess := &session.Session{
		ID:        session.NewSessionID(),
		Directory: dir,
		Title:     "test session",
	}
	if err := store.Create(sess); err != nil {
		t.Fatal(err)
	}
	return NewTaskSummaryTool(store), store
}

func TestTaskSummary_Progress(t *testing.T) {
	tool, store := setupTaskSummaryTest(t)
	tctx := Context{SessionDir: "/tmp", SessionID: "ses_progress"}

	// Create session
	if err := store.Create(&session.Session{ID: session.SessionID("ses_progress"), Directory: "/tmp", Title: "test"}); err != nil {
		t.Fatal(err)
	}

	args, _ := json.Marshal(map[string]string{
		"action":  "progress",
		"topic":   "实现功能",
		"content": "进度 50%",
	})
	res, err := tool.Execute(context.Background(), args, tctx)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res.Output, "进度已更新") {
		t.Fatalf("unexpected output: %s", res.Output)
	}

	s, err := store.Get(session.SessionID("ses_progress"))
	if err != nil {
		t.Fatal(err)
	}
	if want := session.ProgressSummaryPrefix + "[实现功能] 进度 50%"; s.TaskSummary != want {
		t.Fatalf("expected %q, got %q", want, s.TaskSummary)
	}
	if got, ok := session.ProgressSummaryText(s.TaskSummary); !ok || got != "[实现功能] 进度 50%" {
		t.Fatalf("progress text mismatch: %q ok=%v", got, ok)
	}
}

func TestTaskSummary_ProgressOverwrite(t *testing.T) {
	tool, store := setupTaskSummaryTest(t)
	tctx := Context{SessionDir: "/tmp", SessionID: "ses_overwrite"}

	if err := store.Create(&session.Session{ID: session.SessionID("ses_overwrite"), Directory: "/tmp", Title: "test"}); err != nil {
		t.Fatal(err)
	}

	// First progress
	args1, _ := json.Marshal(map[string]string{
		"action":  "progress",
		"topic":   "任务A",
		"content": "进度 50%",
	})
	tool.Execute(context.Background(), args1, tctx)

	// Second progress overwrites
	args2, _ := json.Marshal(map[string]string{
		"action":  "progress",
		"topic":   "任务A",
		"content": "进度 100%",
	})
	tool.Execute(context.Background(), args2, tctx)

	s, _ := store.Get(session.SessionID("ses_overwrite"))
	if want := session.ProgressSummaryPrefix + "[任务A] 进度 100%"; s.TaskSummary != want {
		t.Fatalf("expected overwrite to %q, got %q", want, s.TaskSummary)
	}
}

func TestTaskSummary_ProgressNoTopic(t *testing.T) {
	tool, store := setupTaskSummaryTest(t)
	tctx := Context{SessionDir: "/tmp", SessionID: "ses_notopic"}

	if err := store.Create(&session.Session{ID: session.SessionID("ses_notopic"), Directory: "/tmp", Title: "test"}); err != nil {
		t.Fatal(err)
	}

	args, _ := json.Marshal(map[string]string{
		"action":  "progress",
		"content": "正在构建",
	})
	res, err := tool.Execute(context.Background(), args, tctx)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res.Output, "正在构建") {
		t.Fatalf("unexpected output: %s", res.Output)
	}

	s, _ := store.Get(session.SessionID("ses_notopic"))
	if want := session.ProgressSummaryPrefix + "正在构建"; s.TaskSummary != want {
		t.Fatalf("expected %q, got %q", want, s.TaskSummary)
	}
}

func TestTaskSummary_Create(t *testing.T) {
	tool, store := setupTaskSummaryTest(t)
	tctx := Context{SessionDir: "/tmp", SessionID: "ses_create"}

	if err := store.Create(&session.Session{ID: session.SessionID("ses_create"), Directory: "/tmp", Title: "test"}); err != nil {
		t.Fatal(err)
	}

	// First set progress
	progressArgs, _ := json.Marshal(map[string]string{
		"action":  "progress",
		"topic":   "任务",
		"content": "进行中",
	})
	tool.Execute(context.Background(), progressArgs, tctx)

	// Final summary overwrites progress
	createArgs, _ := json.Marshal(map[string]string{
		"action":  "create",
		"content": "已完成所有改动，go build 通过。",
	})
	res, err := tool.Execute(context.Background(), createArgs, tctx)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res.Output, "已保存") {
		t.Fatalf("unexpected output: %s", res.Output)
	}

	s, _ := store.Get(session.SessionID("ses_create"))
	if s.TaskSummary != "已完成所有改动，go build 通过。" {
		t.Fatalf("expected final summary, got %q", s.TaskSummary)
	}
}

func TestTaskSummary_EmptyContent(t *testing.T) {
	tool, _ := setupTaskSummaryTest(t)
	tctx := Context{SessionDir: "/tmp", SessionID: "ses_empty"}

	args, _ := json.Marshal(map[string]string{
		"action": "progress",
	})
	res, err := tool.Execute(context.Background(), args, tctx)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res.Output, "不能为空") {
		t.Fatalf("expected empty error: %s", res.Output)
	}
}

func TestTaskSummary_InvalidAction(t *testing.T) {
	tool, _ := setupTaskSummaryTest(t)
	tctx := Context{SessionDir: "/tmp", SessionID: "ses_invalid"}

	args, _ := json.Marshal(map[string]string{
		"action":  "delete",
		"content": "test",
	})
	res, err := tool.Execute(context.Background(), args, tctx)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res.Output, "须为") {
		t.Fatalf("expected action error: %s", res.Output)
	}
}

func setupItems(t *testing.T) (TaskSummaryTool, *session.Store, Context) {
	t.Helper()
	tool, store := setupTaskSummaryTest(t)
	tctx := Context{SessionDir: "/tmp", SessionID: "ses_items"}
	if err := store.Create(&session.Session{ID: session.SessionID("ses_items"), Directory: "/tmp", Title: "test"}); err != nil {
		t.Fatal(err)
	}
	return tool, store, tctx
}

func TestTaskSummary_Record(t *testing.T) {
	tool, store, tctx := setupItems(t)

	args, _ := json.Marshal(map[string]string{
		"action":  "record",
		"kind":    "issue",
		"content": "SSE 解析偶发断流",
	})
	res, err := tool.Execute(context.Background(), args, tctx)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res.Output, "已记录") || !contains(res.Output, "itm_") {
		t.Fatalf("expected record output with id: %s", res.Output)
	}

	items, err := store.ListSessionItems(session.SessionID("ses_items"), "issue", "open")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Content != "SSE 解析偶发断流" {
		t.Fatalf("expected 1 open issue, got %+v", items)
	}
}

func TestTaskSummary_RecordDefaultKindAndInvalid(t *testing.T) {
	tool, store, tctx := setupItems(t)

	args, _ := json.Marshal(map[string]string{"action": "record", "content": "补回归测试"})
	if _, err := tool.Execute(context.Background(), args, tctx); err != nil {
		t.Fatal(err)
	}
	items, err := store.ListSessionItems(session.SessionID("ses_items"), "todo", "open")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("expected default kind todo, got %+v", items)
	}

	args, _ = json.Marshal(map[string]string{"action": "record", "kind": "bug", "content": "x"})
	res, err := tool.Execute(context.Background(), args, tctx)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res.Output, "kind 须为") {
		t.Fatalf("expected kind error: %s", res.Output)
	}
}

func TestTaskSummary_DoneAndList(t *testing.T) {
	tool, _, tctx := setupItems(t)

	args, _ := json.Marshal(map[string]string{"action": "record", "kind": "todo", "content": "补文档"})
	res, err := tool.Execute(context.Background(), args, tctx)
	if err != nil {
		t.Fatal(err)
	}
	// Extract the item id from the record output.
	out := res.Output
	start := strings.Index(out, "itm_")
	if start < 0 {
		t.Fatalf("no item id in output: %s", out)
	}
	itemID := out[start:]
	for i, r := range itemID {
		if r == ' ' || r == '（' {
			itemID = itemID[:i]
			break
		}
	}

	args, _ = json.Marshal(map[string]string{"action": "list"})
	res, err = tool.Execute(context.Background(), args, tctx)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res.Output, "补文档") {
		t.Fatalf("expected open item in list: %s", res.Output)
	}

	args, _ = json.Marshal(map[string]string{"action": "done", "id": itemID})
	res, err = tool.Execute(context.Background(), args, tctx)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res.Output, "已标记完成") {
		t.Fatalf("expected done output: %s", res.Output)
	}

	args, _ = json.Marshal(map[string]string{"action": "list"})
	res, err = tool.Execute(context.Background(), args, tctx)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res.Output, "没有 open 状态") {
		t.Fatalf("expected empty open list: %s", res.Output)
	}

	args, _ = json.Marshal(map[string]string{"action": "list", "status": "done"})
	res, err = tool.Execute(context.Background(), args, tctx)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res.Output, "补文档") {
		t.Fatalf("expected done item in list: %s", res.Output)
	}
}

func TestTaskSummary_DoneMissingID(t *testing.T) {
	tool, _, tctx := setupItems(t)

	args, _ := json.Marshal(map[string]string{"action": "done"})
	res, err := tool.Execute(context.Background(), args, tctx)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res.Output, "id 不能为空") {
		t.Fatalf("expected id error: %s", res.Output)
	}

	args, _ = json.Marshal(map[string]string{"action": "done", "id": "itm_nope"})
	res, err = tool.Execute(context.Background(), args, tctx)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res.Output, "not found") {
		t.Fatalf("expected not-found error: %s", res.Output)
	}
}


func TestTaskSummary_RecordIsIdempotent(t *testing.T) {
	tool, _, tctx := setupItems(t)

	args, _ := json.Marshal(map[string]string{
		"action":  "record",
		"kind":    "todo",
		"content": "补一个回归测试",
	})
	first, err := tool.Execute(context.Background(), args, tctx)
	if err != nil {
		t.Fatal(err)
	}
	second, err := tool.Execute(context.Background(), args, tctx)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(second.Output, "已在未完成清单中") {
		t.Fatalf("expected duplicate notice, got %s", second.Output)
	}
	firstID := itemIDFromOutput(t, first.Output)
	if got := itemIDFromOutput(t, second.Output); got != firstID {
		t.Fatalf("expected the same id %s, got %s", firstID, got)
	}
}

func itemIDFromOutput(t *testing.T, out string) string {
	t.Helper()
	start := strings.Index(out, "itm_")
	if start < 0 {
		t.Fatalf("no item id in output: %s", out)
	}
	rest := out[start:]
	for i, r := range rest {
		if r == ' ' || r == '（' {
			return rest[:i]
		}
	}
	return rest
}

func TestTaskSummary_ListCoversWholeDirectory(t *testing.T) {
	tool, store, tctx := setupItems(t)
	// Another session in the same directory records an item.
	if err := store.Create(&session.Session{ID: "ses_other", Directory: "/tmp", Title: "另一个会话"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddSessionItem("ses_other", session.ItemKindTodo, "别的会话留下的待办"); err != nil {
		t.Fatal(err)
	}

	args, _ := json.Marshal(map[string]string{"action": "list"})
	res, err := tool.Execute(context.Background(), args, tctx)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(res.Output, "别的会话留下的待办") {
		t.Fatalf("list should cover the whole directory: %s", res.Output)
	}
	if !contains(res.Output, "另一个会话") {
		t.Fatalf("list should show the originating session: %s", res.Output)
	}
}

func TestTaskSummary_ProgressTruncatesLongContent(t *testing.T) {
	tool, store, tctx := setupItems(t)

	args, _ := json.Marshal(map[string]string{
		"action":  "progress",
		"topic":   "大任务",
		"content": strings.Repeat("长", progressContentChars+200),
	})
	if _, err := tool.Execute(context.Background(), args, tctx); err != nil {
		t.Fatal(err)
	}
	s, err := store.Get("ses_items")
	if err != nil {
		t.Fatal(err)
	}
	body, ok := session.ProgressSummaryText(s.TaskSummary)
	if !ok {
		t.Fatalf("expected a progress summary, got %q", s.TaskSummary)
	}
	if len([]rune(body)) > progressContentChars+len("大任务")+8 {
		t.Fatalf("progress content not capped: %d runes", len([]rune(body)))
	}
}
