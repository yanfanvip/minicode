package tool

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 多仓工作区：会话根下是 source/、web/ 两个子仓。
func newMultiRepoWorkspace(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	mustWrite := func(rel, content string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("source/internal/tool/read.go", "package tool\n")
	mustWrite("web/src/main.ts", "export {}\n")
	return root
}

func TestResolveWorkspacePathRelaxed_Direct(t *testing.T) {
	root := newMultiRepoWorkspace(t)
	got, note := ResolveWorkspacePathRelaxed(root, "", "source/internal/tool/read.go")
	if got != filepath.Join(root, "source", "internal", "tool", "read.go") {
		t.Fatalf("unexpected path: %s", got)
	}
	if note != "" {
		t.Fatalf("direct hit should not produce a note, got %q", note)
	}
}

// 模型漏写子目录前缀（"internal/tool/read.go"）时应回落到一级子目录。
func TestResolveWorkspacePathRelaxed_SubdirFallback(t *testing.T) {
	root := newMultiRepoWorkspace(t)
	got, note := ResolveWorkspacePathRelaxed(root, "", "internal/tool/read.go")
	want := filepath.Join(root, "source", "internal", "tool", "read.go")
	if got != want {
		t.Fatalf("expected %s, got %s", want, got)
	}
	if !strings.Contains(note, "source") {
		t.Fatalf("note should disclose the subdir, got %q", note)
	}
}

// 会话根已经是子仓（.../source）时，模型多写前缀 "source/..." 也应命中。
func TestResolveWorkspacePathRelaxed_StripRedundantPrefix(t *testing.T) {
	workspace := newMultiRepoWorkspace(t)
	sessionDir := filepath.Join(workspace, "source")
	got, note := ResolveWorkspacePathRelaxed(sessionDir, "", "source/internal/tool/read.go")
	want := filepath.Join(sessionDir, "internal", "tool", "read.go")
	if got != want {
		t.Fatalf("expected %s, got %s", want, got)
	}
	if !strings.Contains(note, "冗余前缀") {
		t.Fatalf("note should mention the stripped prefix, got %q", note)
	}
}

// 新建文件（尚不存在）也能按子目录解析：父目录存在即视为命中。
func TestResolveWorkspacePathRelaxed_NewFileInSubdir(t *testing.T) {
	root := newMultiRepoWorkspace(t)
	got, _ := ResolveWorkspacePathRelaxed(root, "", "internal/tool/new_file.go")
	want := filepath.Join(root, "source", "internal", "tool", "new_file.go")
	if got != want {
		t.Fatalf("expected %s, got %s", want, got)
	}
}

// 完全不存在时保持原有 join 语义（返回直接拼接结果，无 note）。
func TestResolveWorkspacePathRelaxed_NotFound(t *testing.T) {
	root := newMultiRepoWorkspace(t)
	got, note := ResolveWorkspacePathRelaxed(root, "", "nope/missing.go")
	if got != filepath.Join(root, "nope", "missing.go") {
		t.Fatalf("unexpected path: %s", got)
	}
	if note != "" {
		t.Fatalf("expected empty note, got %q", note)
	}
}

// 绝对路径原样返回，不被子目录探测改写。
func TestResolveWorkspacePathRelaxed_Absolute(t *testing.T) {
	root := newMultiRepoWorkspace(t)
	abs := filepath.Join(root, "source", "internal", "tool", "read.go")
	got, note := ResolveWorkspacePathRelaxed(root, "", abs)
	if got != abs || note != "" {
		t.Fatalf("absolute path should be returned as-is, got %s / %q", got, note)
	}
}

// 工作区提示文件（.minicode/AGENT.md）仍解析到 projectDir。
func TestResolveWorkspacePathRelaxed_PromptFile(t *testing.T) {
	workspace := newMultiRepoWorkspace(t)
	sessionDir := filepath.Join(workspace, "source")
	got, note := ResolveWorkspacePathRelaxed(sessionDir, workspace, ".minicode/AGENT.md")
	if got != filepath.Join(workspace, ".minicode", "AGENT.md") {
		t.Fatalf("prompt file should resolve under project dir, got %s", got)
	}
	if note != "" {
		t.Fatalf("expected empty note, got %q", note)
	}
}

func TestSubdirHintAndPathErrorHint(t *testing.T) {
	root := newMultiRepoWorkspace(t)
	hint := SubdirHint(root, 8)
	if !strings.Contains(hint, "source/") || !strings.Contains(hint, "web/") {
		t.Fatalf("unexpected hint: %q", hint)
	}

	errHint := pathErrorHint(root, "", "")
	if !strings.Contains(errHint, "source/") || !strings.Contains(errHint, "子目录前缀") {
		t.Fatalf("path error hint should disclose subdirs, got %q", errHint)
	}

	empty := t.TempDir()
	if got := SubdirHint(empty, 8); got != "" {
		t.Fatalf("empty dir should yield empty hint, got %q", got)
	}
}

// 目录名拼错（tools vs tool）时，提示应列出最近存在目录的实际内容。
func TestPathErrorHint_ListsNearestExistingDir(t *testing.T) {
	root := newMultiRepoWorkspace(t)
	abs := filepath.Join(root, "source", "internal", "tools", "x.go")
	hint := pathErrorHint(root, "", abs)
	if !strings.Contains(hint, "最近存在的上级") {
		t.Fatalf("expected nearest-ancestor hint, got %q", hint)
	}
	if !strings.Contains(hint, "tool/") {
		t.Fatalf("expected actual subdir listing (tool/), got %q", hint)
	}
}
