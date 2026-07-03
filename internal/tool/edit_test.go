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

func TestFuzzyFind_LeadingWhitespacePerLine(t *testing.T) {
	// File with 4-space indentation, needle with 2-space
	haystack := "    func main() {\n        fmt.Println(\"hello\")\n    }\n"
	needle := "  func main() {\n    fmt.Println(\"hello\")\n  }"

	match, ok := fuzzyFind(haystack, needle)
	if !ok {
		t.Fatal("expected match with leading whitespace trim, got none")
	}
	if match.Strategy != "leading whitespace trimmed per line" {
		t.Errorf("expected leading whitespace strategy, got %q", match.Strategy)
	}
	got := haystack[match.Start:match.End]
	// Match starts after the first line's leading whitespace (position 4)
	// because leading whitespace was trimmed from the start of each line.
	// Lines 2 and 3 retain their original indentation within the match range.
	want := "func main() {\n        fmt.Println(\"hello\")\n    }"
	if got != want {
		t.Errorf("matched text mismatch:\n got %q\nwant %q", got, want)
	}
}

func TestFuzzyFind_TabToSpaces(t *testing.T) {
	// File uses actual tab character in the middle of a line, needle uses spaces
	// Strategy 5 (leading whitespace trim) won't catch this because the tab is not at line start
	haystack := "result := strings.Split(line, \"\t\")\n"
	needle := "result := strings.Split(line, \"    \")\n"

	match, ok := fuzzyFind(haystack, needle)
	if !ok {
		t.Fatal("expected match with tab normalization, got none")
	}
	if match.Strategy != "tabs normalized to spaces" {
		t.Errorf("expected tabs normalized strategy, got %q", match.Strategy)
	}
	got := haystack[match.Start:match.End]
	want := "result := strings.Split(line, \"\t\")\n"
	if got != want {
		t.Errorf("matched text mismatch:\n got %q\nwant %q", got, want)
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
	orig := "line1\r\nline2\r\nline3\r\n"

	start, end := mapNormToOrig(orig, 6, 6)
	got := orig[start:end]
	if got != "line2\r\n" {
		t.Errorf("mapNormToOrig(6,6) = %q, want %q", got, "line2\r\n")
	}

	start, end = mapNormToOrig(orig, 0, 12)
	got = orig[start:end]
	if got != "line1\r\nline2\r\n" {
		t.Errorf("mapNormToOrig(0,12) = %q, want %q", got, "line1\r\nline2\r\n")
	}
}

func TestMapTrimmedToNorm(t *testing.T) {
	norm := "line1   \nline2   \nline3"
	trimmed := "line1\nline2\nline3"

	normPos := mapTrimmedToNorm(norm, trimmed, 6)
	if normPos != 9 {
		t.Errorf("mapTrimmedToNorm(6) = %d, want 9", normPos)
	}

	normEnd := mapTrimmedToNorm(norm, trimmed, 11)
	if normEnd != 17 {
		t.Errorf("mapTrimmedToNorm(11) = %d, want 17", normEnd)
	}

	normPos2 := mapTrimmedToNorm(norm, trimmed, 12)
	if normPos2 != 18 {
		t.Errorf("mapTrimmedToNorm(12) = %d, want 18", normPos2)
	}
}

func TestMapLeadingTrimmedToNorm(t *testing.T) {
	norm := "   line1\n   line2\nline3"
	trimmed := "line1\nline2\nline3"

	// "line2" in trimmed starts at pos 6
	// In norm, "   line2" starts at pos 9, so "line2" starts at pos 12
	normPos := mapLeadingTrimmedToNorm(norm, trimmed, 6)
	if normPos != 12 {
		t.Errorf("mapLeadingTrimmedToNorm(6) = %d, want 12", normPos)
	}

	// 'l' at start of "line3" in trimmed is at pos 12
	// In norm, "line3" starts at pos 19 (9 + 1 + 9 = 19? Let me recalculate)
	// norm = "   line1\n   line2\nline3"
	// Line 0: "   line1" (8 chars) → normPos 0-7, then \n at 8
	// Line 1: "   line2" (8 chars) → normPos 9-16, then \n at 17
	// Line 2: "line3" (5 chars) → normPos 18-22
	// trimmed = "line1\nline2\nline3"
	// Line 0: "line1" (5 chars) → trimmedPos 0-4, then \n at 5
	// Line 1: "line2" (5 chars) → trimmedPos 6-10, then \n at 11
	// Line 2: "line3" (5 chars) → trimmedPos 12-16
	// "line3" in trimmed starts at pos 12, maps to norm pos 18
	normPos2 := mapLeadingTrimmedToNorm(norm, trimmed, 12)
	if normPos2 != 18 {
		t.Errorf("mapLeadingTrimmedToNorm(12) = %d, want 18", normPos2)
	}
}

func TestMapTabNormalizedToTrimmed(t *testing.T) {
	lead := "\tfunc\t{\n"
	tabNorm := "    func    {\n"

	// Tab at pos 0 in lead maps to 4 spaces in tabNorm
	pos := mapTabNormalizedToTrimmed(lead, tabNorm, 0)
	if pos != 0 {
		t.Errorf("mapTabNormalizedToTrimmed(0) = %d, want 0", pos)
	}

	// "func" starts at pos 4 in tabNorm, maps to pos 1 in lead (after the tab)
	pos = mapTabNormalizedToTrimmed(lead, tabNorm, 4)
	if pos != 1 {
		t.Errorf("mapTabNormalizedToTrimmed(4) = %d, want 1", pos)
	}

	// Second tab at pos 8 in tabNorm maps to pos 5 in lead (the tab after "func")
	pos = mapTabNormalizedToTrimmed(lead, tabNorm, 8)
	if pos != 5 {
		t.Errorf("mapTabNormalizedToTrimmed(8) = %d, want 5", pos)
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
	if err := os.WriteFile(path, []byte("func main() {   \n\tfmt.Println(\"hi\")   \n}   \n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tool := EditTool{}
	ed := editToolContext(dir)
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
	if contains(result.Output, "匹配") {
		t.Errorf("expected exact match (no fuzzy strategy), got: %s", result.Output)
	}
	if !contains(result.Output, "替换了 1 处") {
		t.Errorf("expected '替换了 1 处' in output, got: %s", result.Output)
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
	if !contains(result.Output, "匹配") {
		t.Errorf("expected fuzzy match report in output, got: %s", result.Output)
	}
}

func TestEditTool_LeadingWhitespaceMatching(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.go")
	// File with 4-space indentation
	if err := os.WriteFile(path, []byte("    func main() {\n        fmt.Println(\"hi\")\n    }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tool := EditTool{}
	ed := editToolContext(dir)
	// old_string with 2-space indentation
	args, _ := json.Marshal(map[string]string{
		"path":       "test.go",
		"old_string": "  func main() {\n    fmt.Println(\"hi\")\n  }",
		"new_string": "func main() {}\n",
	})
	result, err := tool.Execute(context.Background(), args, ed)
	if err != nil {
		t.Fatalf("expected success, got error: %v", err)
	}
	if !contains(result.Output, "匹配") {
		t.Errorf("expected fuzzy match report in output, got: %s", result.Output)
	}

	data, _ := os.ReadFile(path)
	got := string(data)
	// The match starts at position 4 (after the first line's leading whitespace),
	// so the original 4-space indentation is preserved.
	want := "    func main() {}\n\n"
	if got != want {
		t.Errorf("file content mismatch:\n got %q\nwant %q", got, want)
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
