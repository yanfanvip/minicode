package files

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDeleteFile(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "test.txt")
	if err := os.WriteFile(path, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := DeleteEntry(root, "test.txt"); err != nil {
		t.Fatalf("DeleteEntry returned error: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("file should have been deleted, stat err = %v", err)
	}
}

func TestDeleteEmptyDir(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "emptydir")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := DeleteEntry(root, "emptydir"); err != nil {
		t.Fatalf("DeleteEntry returned error: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("directory should have been deleted, stat err = %v", err)
	}
}

func TestDeleteNonEmptyDirFails(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "nonempty")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "child.txt"), []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := DeleteEntry(root, "nonempty")
	if err == nil {
		t.Fatal("expected error for non-empty directory, got nil")
	}
}

func TestDeleteProtectedPath(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".minicode"), 0o755); err != nil {
		t.Fatal(err)
	}

	err := DeleteEntry(root, ".minicode")
	if err == nil {
		t.Fatal("expected error for .minicode, got nil")
	}

	err = DeleteEntry(root, ".minicode/MEMORY.md")
	if err == nil {
		t.Fatal("expected error for .minicode/MEMORY.md, got nil")
	}
}

func TestDeleteNonexistent(t *testing.T) {
	root := t.TempDir()
	err := DeleteEntry(root, "nope.txt")
	if err == nil {
		t.Fatal("expected error for nonexistent file, got nil")
	}
}

func TestMoveFile(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "old.txt")
	if err := os.WriteFile(src, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := MoveEntry(root, "old.txt", "new.txt"); err != nil {
		t.Fatalf("MoveEntry returned error: %v", err)
	}

	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatalf("source should have been removed, stat err = %v", err)
	}
	dst := filepath.Join(root, "new.txt")
	data, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("destination should exist: %v", err)
	}
	if string(data) != "data" {
		t.Fatalf("content = %q, want %q", string(data), "data")
	}
}

func TestMoveToSubdir(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "file.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := MoveEntry(root, "file.txt", "sub/file.txt"); err != nil {
		t.Fatalf("MoveEntry returned error: %v", err)
	}

	if _, err := os.Stat(filepath.Join(root, "file.txt")); !os.IsNotExist(err) {
		t.Fatal("source should be removed")
	}
	if _, err := os.Stat(filepath.Join(root, "sub", "file.txt")); err != nil {
		t.Fatalf("destination should exist: %v", err)
	}
}

func TestMoveToExistingDestFails(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("a"), 0o644)
	os.WriteFile(filepath.Join(root, "b.txt"), []byte("b"), 0o644)

	err := MoveEntry(root, "a.txt", "b.txt")
	if err == nil {
		t.Fatal("expected error when destination exists, got nil")
	}
}

func TestMoveProtectedPathFails(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, ".minicode"), 0o755)
	os.MkdirAll(filepath.Join(root, "dest"), 0o755)

	err := MoveEntry(root, ".minicode", "dest/.minicode")
	if err == nil {
		t.Fatal("expected error when moving protected path, got nil")
	}
}

func TestMoveToProtectedPathFails(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "file.txt"), []byte("x"), 0o644)
	os.MkdirAll(filepath.Join(root, ".minicode"), 0o755)

	err := MoveEntry(root, "file.txt", ".minicode/file.txt")
	if err == nil {
		t.Fatal("expected error when destination is protected, got nil")
	}
}

func TestMoveNonexistentSourceFails(t *testing.T) {
	root := t.TempDir()
	err := MoveEntry(root, "nope.txt", "dest.txt")
	if err == nil {
		t.Fatal("expected error for nonexistent source, got nil")
	}
}
