package callgraph

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestGitChangedSourceFiles(t *testing.T) {
	root := t.TempDir()
	runGit(t, root, "init")
	runGit(t, root, "config", "user.email", "test@test.com")
	runGit(t, root, "config", "user.name", "test")

	mainGo := filepath.Join(root, "main.go")
	if err := os.WriteFile(mainGo, []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "add", "main.go")
	runGit(t, root, "commit", "-m", "init")

	if err := os.WriteFile(mainGo, []byte("package main\n\nfunc main() {}\nfunc extra() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	files, err := gitChangedSourceFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0] != "main.go" {
		t.Fatalf("git changed files: got %v", files)
	}
}

func TestRecentlyModifiedSourceFiles(t *testing.T) {
	root := t.TempDir()
	since := time.Now().Add(-time.Second)
	path := filepath.Join(root, "app.py")
	if err := os.WriteFile(path, []byte("def f(): pass\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	files, err := recentlyModifiedSourceFiles(root, since)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0] != "app.py" {
		t.Fatalf("recent files: got %v", files)
	}
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}
