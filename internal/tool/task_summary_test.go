package tool

import (
	"context"
	"encoding/json"
	"path/filepath"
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
	if s.TaskSummary != "[实现功能] 进度 50%" {
		t.Fatalf("expected '[实现功能] 进度 50%%', got %q", s.TaskSummary)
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
	if s.TaskSummary != "[任务A] 进度 100%" {
		t.Fatalf("expected overwrite to 100%%, got %q", s.TaskSummary)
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
	if s.TaskSummary != "正在构建" {
		t.Fatalf("expected '正在构建', got %q", s.TaskSummary)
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
