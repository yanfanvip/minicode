package orient

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStoreDir(t *testing.T) {
	if got := storeDir(Input{WorkDir: "/wt", ProjectDir: "/proj"}); got != "/proj" {
		t.Fatalf("expected /proj, got %q", got)
	}
	if got := storeDir(Input{WorkDir: "/only"}); got != "/only" {
		t.Fatalf("expected /only, got %q", got)
	}
}

func TestBuildLite_MaxBytes(t *testing.T) {
	in := Input{
		WorkDir:       "/tmp/ws",
		DocEmbedOK:    true,
		MemoryEmbedOK: true,
		CallGraphOn:   true,
		MemoryMDLen:   1200,
	}
	out := BuildLite(in)
	if len(out) > MaxLiteBytes+50 {
		t.Fatalf("lite orientation too large: %d bytes (max ~%d)", len(out), MaxLiteBytes)
	}
	if !strings.Contains(out, "项目定向") {
		t.Fatal("expected orientation header")
	}
}

func TestBuildLite_EmptyIndexHint(t *testing.T) {
	in := Input{WorkDir: "/tmp/ws", CallGraphOn: true}
	out := BuildLite(in)
	if !strings.Contains(out, "不会自动构建") && !strings.Contains(out, "grep") {
		t.Fatalf("expected no-auto-build or fallback hint for empty workspace: %q", out)
	}
}

func TestNextStepHint(t *testing.T) {
	hint := nextStepHint(Snapshot{DocFiles: 5, CGNodes: 10}, Input{CallGraphOn: true})
	if !strings.Contains(hint, "project_context") {
		t.Fatalf("expected overview hint: %q", hint)
	}
}

// 多仓工作区披露：概览里应给出一级子目录与相对路径前缀说明。
func TestBuildFull_SubdirDisclosure(t *testing.T) {
	dir := t.TempDir()
	for _, sub := range []string{"source", "web"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	out := BuildFull(Input{WorkDir: dir})
	if !strings.Contains(out, "### 目录结构") {
		t.Fatalf("expected directory section, got %q", out)
	}
	if !strings.Contains(out, "source/") || !strings.Contains(out, "子目录前缀") {
		t.Fatalf("expected subdir hint, got %q", out)
	}
}

func TestSubdirLine_EmptyWhenNoSubdirs(t *testing.T) {
	if got := SubdirLine(t.TempDir()); got != "" {
		t.Fatalf("expected empty hint, got %q", got)
	}
}
