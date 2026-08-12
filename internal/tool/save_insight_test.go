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

func TestSaveInsight_CreateAndUpdate(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	store := note.NewStore(database)
	tool := NewSaveInsightTool(store)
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

func TestSaveInsight_RejectsLongContent(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	tool := NewSaveInsightTool(note.NewStore(database))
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

func TestSaveInsight_SavesToDatabase(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	store := note.NewStore(database)
	tool := NewSaveInsightTool(store)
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
	// Verify note content is persisted in database
	nt, err := store.Get(notes[0].ID)
	if err != nil || nt == nil {
		t.Fatalf("note not found in db: %v", err)
	}
	if !contains(nt.Content, "冲突裁决") {
		t.Fatalf("note content missing expected text: %s", nt.Content)
	}
}
