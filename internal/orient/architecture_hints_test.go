package orient

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestArchitectureModuleHints(t *testing.T) {
	dir := t.TempDir()
	docDir := filepath.Join(dir, "documents")
	if err := os.MkdirAll(docDir, 0o755); err != nil {
		t.Fatal(err)
	}
	md := `| 目录 | 职责 |
|------|------|
| ` + "`internal/agent/`" + ` | Agent 循环 |
| ` + "`internal/tool/`" + ` | 工具实现 |
`
	if err := os.WriteFile(filepath.Join(docDir, "ARCHITECTURE.md"), []byte(md), 0o644); err != nil {
		t.Fatal(err)
	}
	hints := architectureModuleHints(dir, 4)
	if len(hints) < 2 {
		t.Fatalf("expected hints, got %v", hints)
	}
	if !strings.Contains(hints[0], "agent→internal/agent") {
		t.Fatalf("unexpected hint: %q", hints[0])
	}
}
