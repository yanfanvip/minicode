package tool

import (
	"fmt"
	"strings"
	"testing"
)

func TestFormatProjectTreeText_Unlimited(t *testing.T) {
	tree := map[string]any{
		"file1": []string{},
		"file2": []string{"api"},
		"dir1": map[string]any{
			"file1": []string{"nested"},
		},
	}
	got := formatProjectTreeText("data", tree, 0)
	want := strings.TrimSpace(`
| data
|-- file1
|-- file2  [api]
|-- dir1
|--|-- file1  [nested]
`)
	if strings.TrimSpace(got) != want {
		t.Fatalf("unexpected tree output:\n%s", got)
	}
}

func TestFormatProjectTreeText_DefaultDepth(t *testing.T) {
	tree := map[string]any{
		"file1": []string{},
		"dir1": map[string]any{
			"file2": []string{},
			"dir2": map[string]any{
				"deep.go": []string{"deep"},
			},
		},
	}
	got := formatProjectTreeText("data", tree, defaultProjectTreeMaxDepth)
	if !strings.Contains(got, "|-- file1") {
		t.Fatalf("missing depth-1 file:\n%s", got)
	}
	if !strings.Contains(got, "|-- dir1") {
		t.Fatalf("missing depth-1 dir:\n%s", got)
	}
	if !strings.Contains(got, "|--|-- file2") {
		t.Fatalf("missing depth-2 file:\n%s", got)
	}
	if strings.Contains(got, "deep.go") {
		t.Fatalf("depth-4 file should be collapsed:\n%s", got)
	}
	if !strings.Contains(got, "… (+1 files") {
		t.Fatalf("expected collapsed summary for dir2:\n%s", got)
	}
	if !strings.Contains(got, "truncated at depth 3") {
		t.Fatalf("expected truncation footer:\n%s", got)
	}
}

func TestFormatProjectTreeText_MaxDepthOne(t *testing.T) {
	tree := map[string]any{
		"dir1": map[string]any{
			"nested.go": []string{},
		},
	}
	got := formatProjectTreeText("root", tree, 1)
	if strings.Contains(got, "nested.go") {
		t.Fatalf("should not expand below depth 1:\n%s", got)
	}
	if !strings.Contains(got, "|-- dir1  … (+1 files below)") {
		t.Fatalf("expected inline summary:\n%s", got)
	}
}

func TestFormatProjectTreeText_CompactFiles(t *testing.T) {
	tree := map[string]any{
		"bigdir": func() map[string]any {
			dir := make(map[string]any)
			for i := 1; i <= 25; i++ {
				dir[fmt.Sprintf("file%02d.go", i)] = []string{}
			}
			return dir
		}(),
	}
	got := formatProjectTreeText("root", tree, 0)
	if strings.Count(got, ".go\n") != 20 {
		t.Fatalf("expected 20 file lines, got:\n%s", got)
	}
	if !strings.Contains(got, "… (+5 more files — use subdir=\"bigdir\")") {
		t.Fatalf("expected hidden file summary:\n%s", got)
	}
	if !strings.Contains(got, "at most 20 files") {
		t.Fatalf("expected compaction footer:\n%s", got)
	}
}

func TestFormatProjectTreeText_ExactlyMaxFilesPerDir(t *testing.T) {
	dir := make(map[string]any)
	for i := 1; i <= maxFilesPerDir; i++ {
		dir[fmt.Sprintf("f%d.go", i)] = []string{}
	}
	got := formatProjectTreeText("root", map[string]any{"dir": dir}, 0)
	if strings.Contains(got, "more files") {
		t.Fatalf("%d files should not compact:\n%s", maxFilesPerDir, got)
	}
}

func TestResolveProjectTreeMaxDepth(t *testing.T) {
	if resolveProjectTreeMaxDepth(nil) != 3 {
		t.Fatal("nil should default to 3")
	}
	zero := 0
	if resolveProjectTreeMaxDepth(&zero) != 0 {
		t.Fatal("0 should mean unlimited")
	}
	five := 5
	if resolveProjectTreeMaxDepth(&five) != 5 {
		t.Fatal("explicit depth")
	}
}

func TestTreeLinePrefix(t *testing.T) {
	if treeLinePrefix(1) != "|-- " {
		t.Fatalf("depth 1: %q", treeLinePrefix(1))
	}
	if treeLinePrefix(2) != "|--|-- " {
		t.Fatalf("depth 2: %q", treeLinePrefix(2))
	}
}

func TestSortedTreeKeys(t *testing.T) {
	node := map[string]any{"b": 1, "a": 2, "dir": map[string]any{}}
	keys := sortedTreeKeys(node)
	if strings.Join(keys, ",") != "a,b,dir" {
		t.Fatalf("got %v", keys)
	}
}

func TestCountProjectTreeSubtree(t *testing.T) {
	tree := map[string]any{
		"a.go": []string{},
		"sub": map[string]any{
			"b.go": []string{},
			"inner": map[string]any{
				"c.go": []string{},
			},
		},
	}
	files, subdirs := countProjectTreeSubtree(tree)
	if files != 3 || subdirs != 2 {
		t.Fatalf("files=%d subdirs=%d", files, subdirs)
	}
}
