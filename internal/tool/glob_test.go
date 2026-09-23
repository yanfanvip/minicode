package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setupGlobFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := []string{
		"main.go",
		"src/app.go",
		"src/sub/deep.go",
		"internal/tool/glob.go",
		"README.md",
	}
	for _, f := range files {
		full := filepath.Join(dir, f)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("package x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func runGlob(t *testing.T, dir, pattern string) []string {
	t.Helper()
	args, _ := json.Marshal(map[string]string{"pattern": pattern})
	result, err := GlobTool{}.Execute(context.Background(), args, Context{SessionDir: dir})
	if err != nil {
		t.Fatalf("glob %q failed: %v", pattern, err)
	}
	if result.Output == "未找到文件" {
		return nil
	}
	return strings.Split(result.Output, "\n")
}

// TestGlobTool_DoubleStarWithLeadingSegment guards against a regression where
// only the exact "**/<pattern>" shape worked: any "**" pattern with a
// non-empty prefix segment (e.g. "src/**/*.go") silently matched nothing,
// because the old code only trimmed a leading "**/" and then matched the
// (still slash-containing) remainder against a bare filename.
func TestGlobTool_DoubleStarWithLeadingSegment(t *testing.T) {
	dir := setupGlobFixture(t)
	matches := runGlob(t, dir, "src/**/*.go")
	if len(matches) == 0 {
		t.Fatal("expected src/**/*.go to match files under src/, got none")
	}
	want := map[string]bool{"src/app.go": true, "src/sub/deep.go": true}
	for _, m := range matches {
		if !want[filepath.ToSlash(m)] {
			t.Errorf("unexpected match %q", m)
		}
		delete(want, filepath.ToSlash(m))
	}
	if len(want) != 0 {
		t.Errorf("missing expected matches: %v", want)
	}
}

func TestGlobTool_DoubleStarBareSuffix(t *testing.T) {
	dir := setupGlobFixture(t)
	matches := runGlob(t, dir, "**/*.go")
	if len(matches) != 4 {
		t.Fatalf("expected 4 .go files, got %d: %v", len(matches), matches)
	}
}

// TestGlobTool_SimplePatternStaysInSandbox guards against a relative-path
// traversal pattern escaping SessionDir via filepath.Join+Clean.
func TestGlobTool_SimplePatternStaysInSandbox(t *testing.T) {
	dir := setupGlobFixture(t)
	// Create a sibling directory outside dir with a file that would match if
	// the traversal pattern escaped the sandbox.
	parent := filepath.Dir(dir)
	outsideFile := filepath.Join(parent, "outside-marker.go")
	if err := os.WriteFile(outsideFile, []byte("package x"), 0o644); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(outsideFile)

	matches := runGlob(t, dir, "../*.go")
	for _, m := range matches {
		if strings.Contains(m, "outside-marker") {
			t.Fatalf("glob escaped SessionDir and matched %q", m)
		}
	}
}
