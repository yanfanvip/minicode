package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadTool_NegativeOffsetDoesNotPanic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "foo.go")
	if err := os.WriteFile(path, []byte("line1\nline2\nline3\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	args, _ := json.Marshal(map[string]any{"path": "foo.go", "offset": -1})
	result, err := ReadTool{}.Execute(context.Background(), args, Context{SessionDir: dir})
	if err != nil {
		t.Fatalf("expected a clean result (or validation error), got panic-recovered error: %v", err)
	}
	if result.Output == "" {
		t.Fatal("expected non-empty output when offset is clamped to 0")
	}
}

func TestReadTool_StringLineNumbers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "foo.go")
	if err := os.WriteFile(path, []byte("line1\nline2\nline3\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Models often quote numbers or emit float literals despite the schema;
	// both must parse as line numbers instead of failing the whole call.
	for _, args := range []map[string]any{
		{"path": "foo.go", "offset": "1", "limit": "1"},
		{"path": "foo.go", "offset": 1.0, "limit": 1e0},
		{"path": "foo.go", "offset": "1", "limit": 1},
		{"path": "foo.go", "offset": 1, "limit": "1"},
	} {
		raw, _ := json.Marshal(args)
		result, err := ReadTool{}.Execute(context.Background(), raw, Context{SessionDir: dir})
		if err != nil {
			t.Fatalf("args %v: unexpected error: %v", args, err)
		}
		if !strings.Contains(result.Output, "line2") {
			t.Fatalf("args %v: expected line2 in output, got %q", args, result.Output)
		}
		if strings.Contains(result.Output, "line1") {
			t.Fatalf("args %v: offset=1 should skip line1, got %q", args, result.Output)
		}
	}
}

func TestReadTool_StringMaxDepth(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sub", "x.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}

	args, _ := json.Marshal(map[string]any{"path": ".", "max_depth": "1"})
	result, err := ReadTool{}.Execute(context.Background(), args, Context{SessionDir: dir})
	if err != nil {
		t.Fatalf("string max_depth should be accepted: %v", err)
	}
	if strings.Contains(result.Output, "x.txt") {
		t.Fatalf("max_depth=1 should not descend into sub/, got %q", result.Output)
	}
}

func TestReadTool_RejectsNonNumericLineNumbers(t *testing.T) {
	dir := t.TempDir()
	args, _ := json.Marshal(map[string]any{"path": ".", "limit": "abc"})
	read := ReadTool{}
	if _, err := read.Execute(context.Background(), args, Context{SessionDir: dir}); err == nil {
		t.Fatal("expected an error for a non-numeric limit")
	}
}

// 多仓工作区：模型漏写子目录前缀时 read 仍能命中，并在输出中披露解析结果。
func TestReadTool_SubdirFallbackDisclosed(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "source", "internal"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "source", "internal", "foo.go"), []byte("package internal\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	args, _ := json.Marshal(map[string]any{"path": "internal/foo.go"})
	result, err := ReadTool{}.Execute(context.Background(), args, Context{SessionDir: root})
	if err != nil {
		t.Fatalf("expected subdir fallback to resolve, got: %v", err)
	}
	if !strings.Contains(result.Output, "package internal") {
		t.Fatalf("expected file content, got %q", result.Output)
	}
	if !strings.Contains(result.Output, "[路径提示]") || !strings.Contains(result.Output, "source") {
		t.Fatalf("expected path note about subdir, got %q", result.Output)
	}
}

// 文件确实不存在时，错误信息里要带上子目录说明，帮模型自行纠正路径。
func TestReadTool_NotFoundHintListsSubdirs(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "source"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "web"), 0o755); err != nil {
		t.Fatal(err)
	}

	args, _ := json.Marshal(map[string]any{"path": "nope/missing.go"})
	_, err := ReadTool{}.Execute(context.Background(), args, Context{SessionDir: root})
	if err == nil {
		t.Fatal("expected error for missing file")
	}
	msg := err.Error()
	if !strings.Contains(msg, "source/") || !strings.Contains(msg, "子目录前缀") {
		t.Fatalf("error should disclose subdirs, got %q", msg)
	}
}
