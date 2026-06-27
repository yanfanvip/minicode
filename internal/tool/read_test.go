package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadTool_DefaultLineLimit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "big.go")
	var lines []string
	for i := 1; i <= 250; i++ {
		lines = append(lines, fmt.Sprintf("line-%d", i))
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}

	args, err := json.Marshal(struct {
		Path string `json:"path"`
	}{Path: path})
	if err != nil {
		t.Fatal(err)
	}

	result, err := ReadTool{}.Execute(context.Background(), args, Context{SessionDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(result.Output, "\n") > DefaultReadFileLineLimit+5 {
		t.Fatalf("expected about %d lines, got long output:\n%s", DefaultReadFileLineLimit, result.Output[:200])
	}
	if !strings.Contains(result.Output, "more lines") {
		t.Fatal("expected continuation hint")
	}
}
