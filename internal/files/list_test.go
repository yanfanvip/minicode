package files

import (
	"os"
	"path/filepath"
	"testing"
)

func TestListEntriesAllowsMinicodeDirectoryExpansion(t *testing.T) {
	root := t.TempDir()
	minicodeDir := filepath.Join(root, ".minicode")
	if err := os.Mkdir(minicodeDir, 0o755); err != nil {
		t.Fatalf("mkdir .minicode: %v", err)
	}
	if err := os.WriteFile(filepath.Join(minicodeDir, "MEMORY.md"), []byte("memory"), 0o644); err != nil {
		t.Fatalf("write memory file: %v", err)
	}

	entries, err := ListEntries(root, "")
	if err != nil {
		t.Fatalf("ListEntries root returned error: %v", err)
	}

	var minicode Entry
	for _, entry := range entries {
		if entry.Path == ".minicode" {
			minicode = entry
			break
		}
	}
	if !minicode.IsDir {
		t.Fatalf(".minicode entry not found as directory: %+v", minicode)
	}
	if !minicode.Expandable {
		t.Fatalf(".minicode should be expandable")
	}

	children, err := ListEntries(root, ".minicode")
	if err != nil {
		t.Fatalf("ListEntries .minicode returned error: %v", err)
	}
	if len(children) != 1 || children[0].Path != ".minicode/MEMORY.md" {
		t.Fatalf("children = %+v, want MEMORY.md child", children)
	}
}
