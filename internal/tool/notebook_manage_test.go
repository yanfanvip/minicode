package tool

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/note"
)

func TestNotebookManage_Delete(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	store := note.NewStore(database)
	tool := NewNotebookManageTool(store)
	tctx := Context{SessionDir: dir, ProjectDir: dir}

	// Create a note first via NotebookTool
	nbTool := NewNotebookTool(store)
	args, _ := json.Marshal(map[string]string{
		"category": "architecture",
		"topic":    "测试删除",
		"content":  "待删除的笔记。",
	})
	res, err := nbTool.Execute(context.Background(), args, tctx)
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

	// Delete via notebook_manage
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

func TestNotebookManage_Delete_NotFound(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	store := note.NewStore(database)
	tool := NewNotebookManageTool(store)
	tctx := Context{SessionDir: dir, ProjectDir: dir}

	delArgs, _ := json.Marshal(map[string]string{
		"action": "delete",
		"id":     "nonexistent_id",
	})
	delRes, err := tool.Execute(context.Background(), delArgs, tctx)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(delRes.Output, "未找到") {
		t.Fatalf("expected not found message: %s", delRes.Output)
	}
}

func TestNotebookManage_Delete_NoID(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	tool := NewNotebookManageTool(note.NewStore(database))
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

func TestNotebookManage_Search(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	store := note.NewStore(database)
	nbTool := NewNotebookTool(store)
	searchTool := NewNotebookManageTool(store)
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
		nbTool.Execute(context.Background(), args, tctx)
	}

	// Search all
	searchArgs, _ := json.Marshal(map[string]string{
		"action": "search",
	})
	searchRes, err := searchTool.Execute(context.Background(), searchArgs, tctx)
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
	searchRes2, err := searchTool.Execute(context.Background(), searchArgs2, tctx)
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

func TestNotebookManage_Search_Empty(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	tool := NewNotebookManageTool(note.NewStore(database))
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
