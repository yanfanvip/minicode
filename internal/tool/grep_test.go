package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestGrepTool_RelativePathTraversalRejected guards against a relative
// "path" argument (e.g. "../../etc") silently escaping SessionDir via
// filepath.Join's implicit Clean, letting a crafted pattern search file
// contents outside the intended sandbox. An explicit absolute path stays an
// intentional escape hatch (matches read.go); only unintended relative
// traversal is rejected.
func TestGrepTool_RelativePathTraversalRejected(t *testing.T) {
	dir := t.TempDir()
	sessionDir := filepath.Join(dir, "session")
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatal(err)
	}
	outsideFile := filepath.Join(dir, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("top-secret-marker"), 0o644); err != nil {
		t.Fatal(err)
	}

	args, _ := json.Marshal(map[string]string{"pattern": "top-secret-marker", "path": ".."})
	_, err := GrepTool{}.Execute(context.Background(), args, Context{SessionDir: sessionDir})
	if err == nil {
		t.Fatal("expected an error rejecting the out-of-sandbox relative path, got nil")
	}
}

// TestGrepTool_SkipsBinaryFiles guards against grep matching content inside
// binary files (e.g. compiled artifacts containing the pattern bytes), which
// floods results with unreadable output. Files whose header contains a NUL
// byte must be skipped entirely (grep -I semantics).
func TestGrepTool_SkipsBinaryFiles(t *testing.T) {
	dir := t.TempDir()
	// Binary file: contains NUL bytes and the pattern as raw bytes.
	bin := append([]byte("BIN\x00needle\x00"), make([]byte, 64)...)
	if err := os.WriteFile(filepath.Join(dir, "artifact.bin"), bin, 0o644); err != nil {
		t.Fatal(err)
	}
	// Plain text file with the same pattern must still match.
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("needle here"), 0o644); err != nil {
		t.Fatal(err)
	}

	args, _ := json.Marshal(map[string]string{"pattern": "needle"})
	result, err := GrepTool{}.Execute(context.Background(), args, Context{SessionDir: dir})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if strings.Contains(result.Output, "artifact.bin") {
		t.Fatalf("expected binary file to be skipped, got output:\n%s", result.Output)
	}
	if !strings.Contains(result.Output, "a.txt") {
		t.Fatalf("expected text file match, got output:\n%s", result.Output)
	}
}

func TestGrepTool_RelativePathWithinSandboxWorks(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "a.go"), []byte("needle here"), 0o644); err != nil {
		t.Fatal(err)
	}

	args, _ := json.Marshal(map[string]string{"pattern": "needle", "path": "sub"})
	result, err := GrepTool{}.Execute(context.Background(), args, Context{SessionDir: dir})
	if err != nil {
		t.Fatalf("expected search within sandbox to succeed, got %v", err)
	}
	if result.Output == "未找到匹配项" {
		t.Fatal("expected a match within the sandboxed subdirectory")
	}
}
