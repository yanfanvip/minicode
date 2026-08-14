package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/docindex"
	"github.com/prasenjeet-symon/minicode/internal/memory"
	"github.com/prasenjeet-symon/minicode/internal/note"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

// ---------------------------------------------------------------------------
// 测试基础设施
// ---------------------------------------------------------------------------

// benchEnv 为 benchmark 提供一个完整的临时工作区（含 SQLite DB + 所有 store）。
type benchEnv struct {
	dir       string       // 临时工作区根目录
	db        *db.DB
	sessionID session.SessionID
	sessions  *session.Store
	plan      *docindex.Store // 复用 docindex 作为 plan store 的 DB
	docindex  *docindex.Store
	callgraph *callgraph.Store
	note      *note.Store
}

func newBenchEnv(b *testing.B) *benchEnv {
	b.Helper()
	dir := b.TempDir()

	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		b.Fatalf("open db: %v", err)
	}
	b.Cleanup(func() { database.Close() })

	sid := session.SessionID("bench-sess-1")
	sess := session.NewStore(database)
	di := docindex.NewStore(database)
	cg := callgraph.NewStore(database)
	ns := note.NewStore(database)

	// 写一个最小 Go 源文件供 read/grep/glob 使用
	srcDir := filepath.Join(dir, "src")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		b.Fatal(err)
	}

	return &benchEnv{
		dir:       dir,
		db:        database,
		sessionID: sid,
		sessions:  sess,
		docindex:  di,
		callgraph: cg,
		note:      ns,
	}
}

func (e *benchEnv) tctx() Context {
	return Context{
		SessionID:  e.sessionID,
		ProjectDir: e.dir,
		SessionDir: e.dir,
		Ctx:        context.Background(),
	}
}

func (e *benchEnv) planStore() *docindex.Store { return e.docindex }

// ---------------------------------------------------------------------------
// 辅助：序列化参数
// ---------------------------------------------------------------------------

func mustJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

// ---------------------------------------------------------------------------
// 纯本地工具 Benchmark（无外部依赖，无 DB）
// ---------------------------------------------------------------------------

func BenchmarkTool_Read(b *testing.B) {
	dir := b.TempDir()
	// 准备测试文件
	content := []byte("package main\n\nimport \"fmt\"\n\nfunc hello() {\n\tfmt.Println(\"hello\")\n}\n")
	if err := os.WriteFile(filepath.Join(dir, "hello.go"), content, 0o644); err != nil {
		b.Fatal(err)
	}
	tctx := Context{SessionDir: dir, ProjectDir: dir, Ctx: context.Background()}
	args := mustJSON(map[string]any{"path": "hello.go", "limit": 100})

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ReadTool{}.Execute(context.Background(), args, tctx)
	}
}

func BenchmarkTool_Glob(b *testing.B) {
	dir := b.TempDir()
	// 创建一些文件
	for i := 0; i < 20; i++ {
		name := filepath.Join(dir, fmt.Sprintf("file_%d.go", i))
		os.WriteFile(name, []byte("package x\n"), 0o644)
	}
	tctx := Context{SessionDir: dir, ProjectDir: dir, Ctx: context.Background()}
	args := mustJSON(map[string]any{"pattern": "**/*.go"})

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		GlobTool{}.Execute(context.Background(), args, tctx)
	}
}

func BenchmarkTool_Grep(b *testing.B) {
	dir := b.TempDir()
	// 创建多个 Go 文件供搜索
	for i := 0; i < 10; i++ {
		name := filepath.Join(dir, fmt.Sprintf("pkg_%d.go", i))
		src := fmt.Sprintf("package p%d\n\nfunc hello() {}\nfunc world() {}\n", i)
		os.WriteFile(name, []byte(src), 0o644)
	}
	tctx := Context{SessionDir: dir, ProjectDir: dir, Ctx: context.Background()}
	args := mustJSON(map[string]any{"pattern": "func hello"})

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		GrepTool{}.Execute(context.Background(), args, tctx)
	}
}

func BenchmarkTool_Bash(b *testing.B) {
	dir := b.TempDir()
	tctx := Context{SessionDir: dir, ProjectDir: dir, Ctx: context.Background()}
	args := mustJSON(map[string]any{"command": "echo hello", "timeout": 5})

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		BashTool{}.Execute(context.Background(), args, tctx)
	}
}

func BenchmarkTool_Write(b *testing.B) {
	dir := b.TempDir()
	tctx := Context{SessionDir: dir, ProjectDir: dir, Ctx: context.Background()}
	args := mustJSON(map[string]any{"path": "bench_out.txt", "content": "benchmark content line\n"})

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		WriteTool{}.Execute(context.Background(), args, tctx)
	}
}

func BenchmarkTool_Edit(b *testing.B) {
	dir := b.TempDir()
	filePath := filepath.Join(dir, "editable.txt")
	if err := os.WriteFile(filePath, []byte("HELLO WORLD\n"), 0o644); err != nil {
		b.Fatal(err)
	}
	tctx := Context{SessionDir: dir, ProjectDir: dir, Ctx: context.Background()}
	args := mustJSON(map[string]any{
		"path":       "editable.txt",
		"old_string": "HELLO",
		"new_string": "GOODBYE",
	})

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		EditTool{}.Execute(context.Background(), args, tctx)
		// 恢复文件内容
		os.WriteFile(filePath, []byte("HELLO WORLD\n"), 0o644)
	}
}

func BenchmarkTool_Breakdown(b *testing.B) {
	tctx := Context{SessionDir: b.TempDir(), ProjectDir: b.TempDir(), Ctx: context.Background()}
	args := mustJSON(map[string]any{
		"tasks": []map[string]any{
			{
				"title":        "测试任务",
				"description":  "这是一个测试任务",
				"effort":       "S",
				"complexity":   "low",
				"dependencies": []int{},
			},
		},
	})

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		BreakdownTool{}.Execute(context.Background(), args, tctx)
	}
}

// ---------------------------------------------------------------------------
// Store-backed 工具 Benchmark（需要 DB + store）
// ---------------------------------------------------------------------------

func BenchmarkTool_CallGraph_Stats(b *testing.B) {
	env := newBenchEnv(b)
	t := NewCallGraphTool(nil, env.callgraph)
	args := mustJSON(map[string]any{"action": "stats", "directory": env.dir})

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		t.Execute(context.Background(), args, env.tctx())
	}
}

func BenchmarkTool_CallGraph_Search(b *testing.B) {
	env := newBenchEnv(b)
	t := NewCallGraphTool(nil, env.callgraph)
	args := mustJSON(map[string]any{"action": "search", "directory": env.dir, "query": "main"})

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		t.Execute(context.Background(), args, env.tctx())
	}
}

func BenchmarkTool_CodebaseMap(b *testing.B) {
	env := newBenchEnv(b)
	t := NewProjectIndexTool(env.docindex)
	args := mustJSON(map[string]any{"max_depth": 2})

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		t.Execute(context.Background(), args, env.tctx())
	}
}

func BenchmarkTool_ProjectOverview(b *testing.B) {
	env := newBenchEnv(b)
	t := NewProjectOverviewTool(ProjectOverviewOpts{
		DocStore:    env.docindex,
		Callgraph:   env.callgraph,
		NoteStore:   env.note,
		Memory:      func() *memory.Memory { return nil },
		DocEmbedOK:  false,
		CallGraphOn: true,
	})
	args := mustJSON(map[string]any{"include_notes": true})

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		t.Execute(context.Background(), args, env.tctx())
	}
}

func BenchmarkTool_History_Task(b *testing.B) {
	env := newBenchEnv(b)
	ht := NewHistoryTool(env.sessions)
	args := mustJSON(map[string]any{"action": "task"})

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ht.Execute(context.Background(), args, env.tctx())
	}
}

func BenchmarkTool_History_List(b *testing.B) {
	env := newBenchEnv(b)
	ht := NewHistoryTool(env.sessions)
	args := mustJSON(map[string]any{"action": "list"})

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ht.Execute(context.Background(), args, env.tctx())
	}
}

func BenchmarkTool_SaveInsight(b *testing.B) {
	env := newBenchEnv(b)
	t := NewSaveInsightTool(env.note)
	args := mustJSON(map[string]any{
		"category": "architecture",
		"topic":    "benchmark test",
		"content":  "- 测试要点\n- 第二条",
	})

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		t.Execute(context.Background(), args, env.tctx())
	}
}

func BenchmarkTool_MemoryRecall(b *testing.B) {
	env := newBenchEnv(b)
	// Memory(nil) 会直接返回"未启用"，测的是快速退出路径
	t := NewMemoryRecallTool(nil, nil)
	args := mustJSON(map[string]any{"question": "测试问题"})

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		t.Execute(context.Background(), args, env.tctx())
	}
}

// ---------------------------------------------------------------------------
// 跳过 / 特殊工具 Benchmark
// ---------------------------------------------------------------------------

// ask_user 会阻塞等待用户输入，无法自动化测试，仅测参数解析速度
func BenchmarkTool_AskUser_ParseArgs(b *testing.B) {
	// ask_user 会阻塞等待用户输入，仅测序列化成本
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = mustJSON(map[string]any{
			"question":   "选择方案",
			"options":    []map[string]any{{"id": "a", "label": "方案A"}, {"id": "b", "label": "方案B"}},
			"recommended": "a",
		})
	}
}

// web_search 依赖外部网络，仅测参数解析
func BenchmarkTool_WebSearch_ParseArgs(b *testing.B) {
	// web_search 依赖外部网络，仅测序列化成本
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = mustJSON(map[string]any{"query": "golang best practices"})
	}
}

// doc_retrieve 依赖 embedding provider，仅测空 store 时的快速退出
func BenchmarkTool_DocRetrieve(b *testing.B) {
	env := newBenchEnv(b)
	// Embedder 为 nil 时会直接返回错误
	t := NewDocRetrieveTool(env.docindex, nil, env.note, nil)
	args := mustJSON(map[string]any{"query": "测试查询"})

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		t.Execute(context.Background(), args, env.tctx())
	}
}

// ---------------------------------------------------------------------------
// 全工具注册表 Benchmark（测量 Registry.List 遍历）
// ---------------------------------------------------------------------------

func BenchmarkRegistry_List(b *testing.B) {
	env := newBenchEnv(b)
	reg := NewRegistry()
	reg.Register(BashTool{})
	reg.Register(ReadTool{})
	reg.Register(WriteTool{})
	reg.Register(EditTool{})
	reg.Register(GlobTool{})
	reg.Register(GrepTool{})
	reg.Register(BreakdownTool{})
	reg.Register(NewCallGraphTool(nil, env.callgraph))
	reg.Register(NewProjectIndexTool(env.docindex))
	reg.Register(NewProjectOverviewTool(ProjectOverviewOpts{
		DocStore: env.docindex, Callgraph: env.callgraph, NoteStore: env.note,
		Memory: func() *memory.Memory { return nil }, CallGraphOn: true,
	}))
	reg.Register(NewDocRetrieveTool(env.docindex, nil, env.note, nil))
	reg.Register(NewSaveInsightTool(env.note))
	reg.Register(NewHistoryTool(env.sessions))

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		reg.List()
	}
}

// ---------------------------------------------------------------------------
// 统一全工具 Benchmark（用 table-driven 方式跑所有可自动化测试的工具）
// ---------------------------------------------------------------------------

func BenchmarkAllTools(b *testing.B) {
	env := newBenchEnv(b)
	tctx := env.tctx()

	type toolCase struct {
		name string
		t    ToolDef
		args json.RawMessage
	}

	cases := []toolCase{
		{"read", ReadTool{}, mustJSON(map[string]any{
			"path": "src/main.go", "limit": 100,
		})},
		{"glob", GlobTool{}, mustJSON(map[string]any{
			"pattern": "**/*.go",
		})},
		{"grep", GrepTool{}, mustJSON(map[string]any{
			"pattern": "func main",
		})},
		{"bash", BashTool{}, mustJSON(map[string]any{
			"command": "echo hello", "timeout": 5,
		})},
		{"callgraph/stats", NewCallGraphTool(nil, env.callgraph), mustJSON(map[string]any{
			"action": "stats", "directory": env.dir,
		})},
		{"callgraph/search", NewCallGraphTool(nil, env.callgraph), mustJSON(map[string]any{
			"action": "search", "directory": env.dir, "query": "main",
		})},
		{"codebase_map", NewProjectIndexTool(env.docindex), mustJSON(map[string]any{
			"max_depth": 1,
		})},
		{"project_overview", NewProjectOverviewTool(ProjectOverviewOpts{
			DocStore: env.docindex, Callgraph: env.callgraph, NoteStore: env.note,
			Memory: func() *memory.Memory { return nil }, CallGraphOn: true,
		}), mustJSON(map[string]any{})},
		{"history/task", NewHistoryTool(env.sessions), mustJSON(map[string]any{
			"action": "task",
		})},
		{"history/list", NewHistoryTool(env.sessions), mustJSON(map[string]any{
			"action": "list",
		})},
		{"save_insight", NewSaveInsightTool(env.note), mustJSON(map[string]any{
			"category": "architecture", "topic": "bench", "content": "- note",
		})},
		{"memory_recall", NewMemoryRecallTool(nil, nil), mustJSON(map[string]any{
			"question": "test",
		})},
		{"doc_retrieve", NewDocRetrieveTool(env.docindex, nil, env.note, nil), mustJSON(map[string]any{
			"query": "test",
		})},
	}

	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				tc.t.Execute(context.Background(), tc.args, tctx)
			}
		})
	}
}
