package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestFuzzyFind_ExactMatch(t *testing.T) {
	haystack := "aaa\nbbb\nccc\n"
	needle := "bbb\nccc\n"

	m, _, ok := fuzzyFind(haystack, needle)
	if !ok {
		t.Fatal("expected match, got none")
	}
	got := haystack[m.Start:m.End]
	if got != needle {
		t.Errorf("matched text mismatch:\n got %q\nwant %q", got, needle)
	}
}

func TestFuzzyFind_NoMatch(t *testing.T) {
	haystack := "aaa\nbbb\nccc\n"
	needle := "xyz"

	_, _, ok := fuzzyFind(haystack, needle)
	if ok {
		t.Fatal("expected no match, got one")
	}
}

func TestFuzzyFind_EmptyStrings(t *testing.T) {
	_, _, ok := fuzzyFind("", "")
	if !ok {
		t.Fatal("expected match for empty strings")
	}

	_, _, ok = fuzzyFind("nonempty", "")
	if !ok {
		t.Fatal("expected match for empty needle")
	}
}

func TestFuzzyFind_LeadingWhitespacePerLine(t *testing.T) {
	// File with 4-space indentation, needle with 2-space
	haystack := "    func main() {\n        fmt.Println(\"hello\")\n    }\n"
	needle := "  func main() {\n    fmt.Println(\"hello\")\n  }"

	match, _, ok := fuzzyFind(haystack, needle)
	if !ok {
		t.Fatal("expected match with leading whitespace trim, got none")
	}
	if match.Strategy != "leading-ws-per-line" {
		t.Errorf("expected leading-ws-per-line strategy, got %q", match.Strategy)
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

	match, _, ok := fuzzyFind(haystack, needle)
	if !ok {
		t.Fatal("expected match with tab normalization, got none")
	}
	if match.Strategy != "tab-normalized" {
		t.Errorf("expected tab-normalized strategy, got %q", match.Strategy)
	}
	got := haystack[match.Start:match.End]
	want := "result := strings.Split(line, \"\t\")\n"
	if got != want {
		t.Errorf("matched text mismatch:\n got %q\nwant %q", got, want)
	}
}

func TestTrimTrailingPerLine(t *testing.T) {
	input := "hello   \nworld\t \nfoo\n"
	want := "hello\nworld\nfoo\n"
	got := trimTrailingPerLine(input)
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestMapCRLFRange(t *testing.T) {
	orig := "line1\r\nline2\r\nline3\r\n"

	// Map normalized range [6, 12) which is "line2\n" back to CRLF original
	start, end := mapCRLFRange(orig, 6, 12)
	got := orig[start:end]
	if got != "line2\r\n" {
		t.Errorf("mapCRLFRange(6,12) = %q, want %q", got, "line1\r\nline2\r\n")
	}

	start, end = mapCRLFRange(orig, 0, 12)
	got = orig[start:end]
	if got != "line1\r\nline2\r\n" {
		t.Errorf("mapCRLFRange(0,12) = %q, want %q", got, "line1\r\nline2\r\n")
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

	// Position 0 in trimmed ('l' in "line1") maps to position 3 in norm (after "   ")
	normPos := mapLeadingTrimmedToNorm(norm, trimmed, 0)
	if normPos != 3 {
		t.Errorf("mapLeadingTrimmedToNorm(0) = %d, want 3", normPos)
	}

	// "line2" in trimmed starts at pos 6
	// In norm, "   line2" starts at pos 9, so "line2" starts at pos 12
	normPos = mapLeadingTrimmedToNorm(norm, trimmed, 6)
	if normPos != 12 {
		t.Errorf("mapLeadingTrimmedToNorm(6) = %d, want 12", normPos)
	}

	// 'l' at start of "line3" in trimmed is at pos 12
	// In norm, "line3" starts at pos 18
	normPos2 := mapLeadingTrimmedToNorm(norm, trimmed, 12)
	if normPos2 != 18 {
		t.Errorf("mapLeadingTrimmedToNorm(12) = %d, want 18", normPos2)
	}
}

func TestMapTabsToNorm(t *testing.T) {
	lead := "\tfunc\t{\n"
	tabNorm := "    func    {\n"

	// Tab at pos 0 in lead maps to 4 spaces in tabNorm
	pos := mapTabsToNorm(lead, tabNorm, 0)
	if pos != 0 {
		t.Errorf("mapTabsToNorm(0) = %d, want 0", pos)
	}

	// "func" starts at pos 4 in tabNorm, maps to pos 1 in lead (after the tab)
	pos = mapTabsToNorm(lead, tabNorm, 4)
	if pos != 1 {
		t.Errorf("mapTabsToNorm(4) = %d, want 1", pos)
	}

	// Second tab at pos 8 in tabNorm maps to pos 5 in lead (the tab after "func")
	pos = mapTabsToNorm(lead, tabNorm, 8)
	if pos != 5 {
		t.Errorf("mapTabsToNorm(8) = %d, want 5", pos)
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
	if !contains(result.Output, "已替换。") {
		t.Errorf("expected exact match (no fuzzy strategy), got: %s", result.Output)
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
	if !contains(result.Output, "匹配成功") {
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
	if !contains(result.Output, "匹配成功") {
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

// --- New feature tests: regex, line range, combined fuzzy ---

func TestEditTool_RegexMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	if err := os.WriteFile(path, []byte("hello world 123 foo"), 0o644); err != nil {
		t.Fatal(err)
	}

	tool := EditTool{}
	ed := editToolContext(dir)
	args, _ := json.Marshal(map[string]interface{}{
		"path":       "test.txt",
		"old_string": `\d+`,
		"new_string": "REPLACED",
		"use_regex":  true,
	})
	result, err := tool.Execute(context.Background(), args, ed)
	if err != nil {
		t.Fatalf("expected success, got error: %v", err)
	}
	if !contains(result.Output, "正则") {
		t.Errorf("expected regex output message, got: %s", result.Output)
	}

	data, _ := os.ReadFile(path)
	got := string(data)
	want := "hello world REPLACED foo"
	if got != want {
		t.Errorf("file content mismatch:\n got %q\nwant %q", got, want)
	}
}

func TestEditTool_RegexNoMatch(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	if err := os.WriteFile(path, []byte("hello world"), 0o644); err != nil {
		t.Fatal(err)
	}

	tool := EditTool{}
	ed := editToolContext(dir)
	args, _ := json.Marshal(map[string]interface{}{
		"path":       "test.txt",
		"old_string": `\d+`,
		"new_string": "REPLACED",
		"use_regex":  true,
	})
	_, err := tool.Execute(context.Background(), args, ed)
	if err == nil {
		t.Fatal("expected error for no regex match")
	}
}

func TestEditTool_RegexMultipleMatches(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	if err := os.WriteFile(path, []byte("a1b2c3"), 0o644); err != nil {
		t.Fatal(err)
	}

	tool := EditTool{}
	ed := editToolContext(dir)
	args, _ := json.Marshal(map[string]interface{}{
		"path":       "test.txt",
		"old_string": `\d`,
		"new_string": "X",
		"use_regex":  true,
	})
	_, err := tool.Execute(context.Background(), args, ed)
	if err == nil {
		t.Fatal("expected error for multiple regex matches")
	}
}

func TestEditTool_RegexInvalid(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	if err := os.WriteFile(path, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	tool := EditTool{}
	ed := editToolContext(dir)
	args, _ := json.Marshal(map[string]interface{}{
		"path":       "test.txt",
		"old_string": `[invalid`,
		"new_string": "X",
		"use_regex":  true,
	})
	_, err := tool.Execute(context.Background(), args, ed)
	if err == nil {
		t.Fatal("expected error for invalid regex")
	}
}

func TestEditTool_LineRangeMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	if err := os.WriteFile(path, []byte("line1\nline2\nline3\nline4\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tool := EditTool{}
	ed := editToolContext(dir)
	args, _ := json.Marshal(map[string]interface{}{
		"path":       "test.txt",
		"new_string": "REPLACED_A\nREPLACED_B",
		"start_line": 2,
		"end_line":   3,
	})
	result, err := tool.Execute(context.Background(), args, ed)
	if err != nil {
		t.Fatalf("expected success, got error: %v", err)
	}
	if !contains(result.Output, "第 2-3 行") {
		t.Errorf("expected line range output, got: %s", result.Output)
	}

	data, _ := os.ReadFile(path)
	got := string(data)
	want := "line1\nREPLACED_A\nREPLACED_B\nline4\n"
	if got != want {
		t.Errorf("file content mismatch:\n got %q\nwant %q", got, want)
	}
}

func TestEditTool_LineRangeSingleLine(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	if err := os.WriteFile(path, []byte("line1\nline2\nline3\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tool := EditTool{}
	ed := editToolContext(dir)
	args, _ := json.Marshal(map[string]interface{}{
		"path":       "test.txt",
		"new_string": "REPLACED",
		"start_line": 2,
	})
	_, err := tool.Execute(context.Background(), args, ed)
	if err != nil {
		t.Fatalf("expected success, got error: %v", err)
	}

	data, _ := os.ReadFile(path)
	got := string(data)
	want := "line1\nREPLACED\nline3\n"
	if got != want {
		t.Errorf("file content mismatch:\n got %q\nwant %q", got, want)
	}
}

func TestEditTool_LineRangeOutOfBounds(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	if err := os.WriteFile(path, []byte("line1\nline2\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tool := EditTool{}
	ed := editToolContext(dir)
	args, _ := json.Marshal(map[string]interface{}{
		"path":       "test.txt",
		"new_string": "REPLACED",
		"start_line": 10,
	})
	_, err := tool.Execute(context.Background(), args, ed)
	if err == nil {
		t.Fatal("expected error for out-of-bounds line")
	}
}

func TestEditTool_CombinedFuzzy_TrailingAndLeading(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	// File has trailing whitespace AND different indentation
	if err := os.WriteFile(path, []byte("hello   \n    world\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tool := EditTool{}
	ed := editToolContext(dir)
	args, _ := json.Marshal(map[string]string{
		"path":       "test.txt",
		"old_string": "hello\nworld",
		"new_string": "replaced\n",
	})
	result, err := tool.Execute(context.Background(), args, ed)
	if err != nil {
		t.Fatalf("expected success with combined fuzzy, got error: %v", err)
	}
	if !contains(result.Output, "匹配成功") {
		t.Errorf("expected fuzzy match report, got: %s", result.Output)
	}

	data, _ := os.ReadFile(path)
	got := string(data)
	want := "replaced\n\n"
	if got != want {
		t.Errorf("file content mismatch:\n got %q\nwant %q", got, want)
	}
}

func TestEditTool_CombinedFuzzy_TabsAndIndentation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.go")
	// File uses tabs + has indentation differences from needle
	if err := os.WriteFile(path, []byte("func main() {\n\tfmt.Println(\"hi\")\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tool := EditTool{}
	ed := editToolContext(dir)
	args, _ := json.Marshal(map[string]string{
		"path":       "test.go",
		"old_string": "  func main() {\n    fmt.Println(\"hi\")\n  }",
		"new_string": "func main() {}\n",
	})
	result, err := tool.Execute(context.Background(), args, ed)
	if err != nil {
		t.Fatalf("expected success with tab+indent fuzzy, got error: %v", err)
	}
	if !contains(result.Output, "匹配成功") {
		t.Errorf("expected fuzzy match report, got: %s", result.Output)
	}

	data, _ := os.ReadFile(path)
	got := string(data)
	want := "func main() {}\n\n"
	if got != want {
		t.Errorf("file content mismatch:\n got %q\nwant %q", got, want)
	}
}

func TestEditTool_NoOldStringError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	if err := os.WriteFile(path, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	tool := EditTool{}
	ed := editToolContext(dir)
	args, _ := json.Marshal(map[string]string{
		"path":       "test.txt",
		"new_string": "world",
	})
	_, err := tool.Execute(context.Background(), args, ed)
	if err == nil {
		t.Fatal("expected error when old_string is missing")
	}
}

func TestEditTool_RegexAndStartLineConflict(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	if err := os.WriteFile(path, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	tool := EditTool{}
	ed := editToolContext(dir)
	args, _ := json.Marshal(map[string]interface{}{
		"path":       "test.txt",
		"old_string": "hello",
		"new_string": "world",
		"use_regex":  true,
		"start_line": 1,
	})
	_, err := tool.Execute(context.Background(), args, ed)
	if err == nil {
		t.Fatal("expected error when use_regex and start_line are both set")
	}
}
