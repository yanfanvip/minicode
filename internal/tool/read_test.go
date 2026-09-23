package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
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
