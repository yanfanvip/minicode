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
