package semantic

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFindGoModDirFindsNearestAncestor(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	child := filepath.Join(root, "workspace", "source")
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatal(err)
	}
	goMod := filepath.Join(root, "workspace", "go.mod")
	if err := os.WriteFile(goMod, []byte("module example.com/test\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := findGoModDir(child)
	want := filepath.Dir(goMod)
	if got != want {
		t.Fatalf("findGoModDir(%q) = %q, want %q", child, got, want)
	}
}

func TestFindGoModDirReturnsEmptyWhenMissing(t *testing.T) {
	t.Parallel()

	if got := findGoModDir(""); got != "" {
		t.Fatalf("findGoModDir(empty) = %q, want empty", got)
	}
}

func TestParseGoModDepsAcceptsAncestorModule(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	child := filepath.Join(root, "workspace", "source")
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatal(err)
	}
	goMod := filepath.Join(root, "workspace", "go.mod")
	content := "module example.com/test\n\nrequire github.com/example/dep v1.0.0\n"
	if err := os.WriteFile(goMod, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	deps := parseGoModDeps(findGoModDir(child))
	if len(deps) != 1 || deps[0] != "github.com/example/dep" {
		t.Fatalf("parseGoModDeps() = %#v, want one dependency", deps)
	}
}

func TestGoDiagnosticsReportsAncestorModule(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	child := filepath.Join(root, "workspace", "source")
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatal(err)
	}
	goMod := filepath.Join(root, "workspace", "go.mod")
	if err := os.WriteFile(goMod, []byte("module example.com/test\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	goModDir := findGoModDir(child)
	absChild, err := filepath.Abs(child)
	if err != nil {
		t.Fatal(err)
	}
	if goModDir == absChild {
		t.Fatal("findGoModDir unexpectedly returned requested directory")
	}
	if !strings.Contains(goModDir, "workspace") {
		t.Fatalf("findGoModDir(%q) = %q, want ancestor workspace", child, goModDir)
	}
}
