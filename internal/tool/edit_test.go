package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestFuzzyFind_ExactMatch(t *testing.T) {
	haystack := "func main() {\n\tfmt.Println(\"hello\")\n}\n"
	needle := "func main() {\n\tfmt.Println(\"hello\")\n}"

	match, ok := fuzzyFind(haystack, needle)
	if !ok {
		t.Fatal("expected match, got none")
	}
	if match.Strategy != "" {
		t.Errorf("expected no strategy (exact), got %q", match.Strategy)
	}
	got := haystack[match.Start:match.End]
	if got != needle {
		t.Errorf("matched text mismatch:\n got %q\nwant %q", got, needle)
	}
}

func TestFuzzyFind_CRLF(t *testing.T) {
	haystack := "line1\r\nline2\r\nline3\r\n"
	needle := "line1\nline2\n"

	match, ok := fuzzyFind(haystack, needle)
	if !ok {
		t.Fatal("expected match with CRLF normalization, got none")
	}
	if match.Strategy != "CRLF normalization" {
		t.Errorf("expected CRLF strategy, got %q", match.Strategy)
	}
	got := haystack[match.Start:match.End]
	if got != "line1\r\nline2\r\n" {
		t.Errorf("expected original text 'line1\\r\\nline2\\r\\n', got %q", got)
	}
}

func TestFuzzyFind_TrailingWhitespace(t *testing.T) {
	haystack := "func main() {   \n\tfmt.Println(\"hello\")   \n}   \n"
	needle := "func main() {\n\tfmt.Println(\"hello\")\n}"

	match, ok := fuzzyFind(haystack, needle)
	if !ok {
		t.Fatal("expected match with trailing whitespace trim, got none")
	}
	if match.Strategy != "line trailing whitespace trimmed" {
		t.Errorf("expected trailing whitespace strategy, got %q", match.Strategy)
	}
	got := haystack[match.Start:match.End]
	// Match includes trailing whitespace on all matched lines
	want := "func main() {   \n\tfmt.Println(\"hello\")   \n}   "
	if got != want {
		t.Errorf("matched text should include trailing whitespace per line:\n got %q\nwant %q", got, want)
	}
}

func TestFuzzyFind_TrailingWhitespaceAndCRLF(t *testing.T) {
	haystack := "func main() {   \r\n\tfmt.Println(\"hello\")   \r\n}   \r\n"
	needle := "func main() {\n\tfmt.Println(\"hello\")\n}"

	match, ok := fuzzyFind(haystack, needle)
	if !ok {
		t.Fatal("expected match, got none")
	}
	if match.Strategy != "line trailing whitespace trimmed" {
		t.Errorf("expected trailing whitespace strategy, got %q", match.Strategy)
	}
	got := haystack[match.Start:match.End]
	want := "func main() {   \r\n\tfmt.Println(\"hello\")   \r\n}   "
	if got != want {
		t.Errorf("matched text mismatch:\n got %q\nwant %q", got, want)
	}
}

func TestFuzzyFind_OverallTrim(t *testing.T) {
	haystack := "aaa\nbbb\nccc\n"
	needle := "  bbb\n  "

	match, ok := fuzzyFind(haystack, needle)
	if !ok {
		t.Fatal("expected match with overall trim, got none")
	}
	if match.Strategy != "whitespace trimmed" {
		t.Errorf("expected whitespace trimmed strategy, got %q", match.Strategy)
	}
	got := haystack[match.Start:match.End]
	// After trimming needle's leading/trailing whitespace, "bbb" matches.
	// The mapping should find "bbb" in the haystack.
	want := "bbb"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestFuzzyFind_NoMatch(t *testing.T) {
	haystack := "aaa\nbbb\nccc\n"
	needle := "xyz"

	_, ok := fuzzyFind(haystack, needle)
	if ok {
		t.Fatal("expected no match, got one")
	}
}

func TestFuzzyFind_EmptyStrings(t *testing.T) {
	_, ok := fuzzyFind("", "")
	if !ok {
		t.Fatal("expected match for empty strings")
	}

	_, ok = fuzzyFind("nonempty", "")
	if !ok {
		t.Fatal("expected match for empty needle")
	}
}

func TestTrimLinesTrailingSpace(t *testing.T) {
	input := "hello   \nworld\t \nfoo\n"
	want := "hello\nworld\nfoo\n"
	got := trimLinesTrailingSpace(input)
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestMapNormToOrig(t *testing.T) {
	// Original has CRLF, normalized has LF
	orig := "line1\r\nline2\r\nline3\r\n"

	// In normalized: "line1\nline2\nline3\n"
	// "line2\n" starts at norm pos 6, len 6
	start, end := mapNormToOrig(orig, 6, 6)
	got := orig[start:end]
	if got != "line2\r\n" {
		t.Errorf("mapNormToOrig(6,6) = %q, want %q", got, "line2\r\n")
	}

	// "line1\nline2\n" starts at norm pos 0, len 12
	start, end = mapNormToOrig(orig, 0, 12)
	got = orig[start:end]
	if got != "line1\r\nline2\r\n" {
		t.Errorf("mapNormToOrig(0,12) = %q, want %q", got, "line1\r\nline2\r\n")
	}
}

func TestMapTrimmedToNorm(t *testing.T) {
	// norm = "line1   \nline2   \nline3"
	// trimmed = "line1\nline2\nline3"
	norm := "line1   \nline2   \nline3"
	trimmed := "line1\nline2\nline3"

	// "line2" in trimmed starts at pos 6, maps to norm pos 9
	normPos := mapTrimmedToNorm(norm, trimmed, 6)
	if normPos != 9 {
		t.Errorf("mapTrimmedToNorm(6) = %d, want 9", normPos)
	}

	// '\n' after "line2" in trimmed is at pos 11, maps to '\n' after "line2   " in norm (pos 17)
	normEnd := mapTrimmedToNorm(norm, trimmed, 11)
	if normEnd != 17 {
		t.Errorf("mapTrimmedToNorm(11) = %d, want 17", normEnd)
	}

	// 'l' at start of "line3" in trimmed is at pos 12, maps to norm pos 18
	normPos2 := mapTrimmedToNorm(norm, trimmed, 12)
	if normPos2 != 18 {
		t.Errorf("mapTrimmedToNorm(12) = %d, want 18", normPos2)
	}
}

// --- EditTool integration tests ---

func editToolContext(dir string) Context {
	return Context{
		SessionDir: dir,
		ProjectDir: dir,
	}
}

func TestEditTool_CRLFMatching(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	// Write file with CRLF line endings
	if err := os.WriteFile(path, []byte("line1\r\nline2\r\nline3\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tool := EditTool{}
	ed := editToolContext(dir)
	args, _ := json.Marshal(map[string]string{
		"path":       "test.txt",
		"old_string": "line1\nline2\n",
		"new_string": "replaced\n",
	})
	result, err := tool.Execute(context.Background(), args, ed)
	if err != nil {
		t.Fatalf("expected success, got error: %v", err)
	}
	if result.Output == "" {
		t.Error("expected non-empty output")
	}

	data, _ := os.ReadFile(path)
	got := string(data)
	want := "replaced\nline3\r\n"
	if got != want {
		t.Errorf("file content mismatch:\n got %q\nwant %q", got, want)
	}
}

func TestEditTool_TrailingWhitespaceMatching(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.go")
	// Write file with trailing whitespace
	if err := os.WriteFile(path, []byte("func main() {   \n\tfmt.Println(\"hi\")   \n}   \n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tool := EditTool{}
	ed := editToolContext(dir)
	// old_string without trailing whitespace
	args, _ := json.Marshal(map[string]string{
		"path":       "test.go",
		"old_string": "func main() {\n\tfmt.Println(\"hi\")\n}",
		"new_string": "func main() {}\n",
	})
	result, err := tool.Execute(context.Background(), args, ed)
	if err != nil {
		t.Fatalf("expected success, got error: %v", err)
	}
	_ = result

	data, _ := os.ReadFile(path)
	got := string(data)
	// The trailing \n in the file is not part of the match, so the replacement
	// produces the new text followed by the original trailing \n.
	want := "func main() {}\n\n"
	if got != want {
		t.Errorf("file content mismatch:\n got %q\nwant %q", got, want)
	}
}

func TestEditTool_ExactMatchPreferred(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	content := "aaa\nbbb\nccc\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	tool := EditTool{}
	ed := editToolContext(dir)
	args, _ := json.Marshal(map[string]string{
		"path":       "test.txt",
		"old_string": "aaa\nbbb\n",
		"new_string": "replaced\n",
	})
	result, err := tool.Execute(context.Background(), args, ed)
	if err != nil {
		t.Fatalf("expected success, got error: %v", err)
	}
	// Should not mention any fuzzy strategy
	if contains(result.Output, "matched via") {
		t.Errorf("expected exact match (no fuzzy strategy), got: %s", result.Output)
	}
	if !contains(result.Output, "replaced 1 occurrence") {
		t.Errorf("expected 'replaced 1 occurrence' in output, got: %s", result.Output)
	}
}

func TestEditTool_NoMatch(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	if err := os.WriteFile(path, []byte("hello world"), 0o644); err != nil {
		t.Fatal(err)
	}

	tool := EditTool{}
	ed := editToolContext(dir)
	args, _ := json.Marshal(map[string]string{
		"path":       "test.txt",
		"old_string": "not found",
		"new_string": "replacement",
	})
	_, err := tool.Execute(context.Background(), args, ed)
	if err == nil {
		t.Fatal("expected error for no match")
	}
}

func TestEditTool_FuzzyMatchReported(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	// File with trailing whitespace
	if err := os.WriteFile(path, []byte("hello   \nworld\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tool := EditTool{}
	ed := editToolContext(dir)
	args, _ := json.Marshal(map[string]string{
		"path":       "test.txt",
		"old_string": "hello\nworld\n",
		"new_string": "replaced\n",
	})
	result, err := tool.Execute(context.Background(), args, ed)
	if err != nil {
		t.Fatalf("expected success, got error: %v", err)
	}
	if !contains(result.Output, "matched via") {
		t.Errorf("expected fuzzy match report in output, got: %s", result.Output)
	}
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && searchString(s, substr)
}

func searchString(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
