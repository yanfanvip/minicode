package orient

import (
	"strings"
	"testing"
)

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
	if !strings.Contains(out, "索引未构建") && !strings.Contains(out, "无文档索引") {
		t.Fatalf("expected index hint for empty workspace: %q", out)
	}
}

func TestNextStepHint(t *testing.T) {
	hint := nextStepHint(Snapshot{DocFiles: 5, CGNodes: 10}, Input{CallGraphOn: true})
	if !strings.Contains(hint, "project_overview") {
		t.Fatalf("expected overview hint: %q", hint)
	}
}
