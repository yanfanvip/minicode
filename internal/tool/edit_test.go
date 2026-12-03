package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	"github.com/prasenjeet-symon/minicode/internal/db"
)

// ---------------------------------------------------------------------------
// mapLeadingTrimmedToNorm — 修复验证
// ---------------------------------------------------------------------------

func TestMapLeadingTrimmedToNorm_BasicOffset(t *testing.T) {
	norm := "  hello world"
	trimmed := trimLeadingSpacePerLine(norm)
	if trimmed != "hello world" {
		t.Fatalf("trimLeadingSpacePerLine: got %q", trimmed)
	}
	if got := mapLeadingTrimmedToNorm(norm, trimmed, 0); got != 2 {
		t.Errorf("pos=0: want 2, got %d", got)
	}
	// pos=5 → ' ' between hello/world → normOffset 7
	if got := mapLeadingTrimmedToNorm(norm, trimmed, 5); got != 7 {
		t.Errorf("pos=5 (internal space): want 7, got %d", got)
	}
	if got := mapLeadingTrimmedToNorm(norm, trimmed, 11); got != 13 {
		t.Errorf("pos=11 (last char): want 13, got %d", got)
	}
	if got := mapLeadingTrimmedToNorm(norm+"\nmore", trimmed+"\nmore", len(trimmed)); got != len(norm) {
		t.Errorf("pos=\\n: want %d, got %d", len(norm), got)
	}
}

func TestMapLeadingTrimmedToNorm_MultiLine(t *testing.T) {
	norm := "  line1\n    line2\n  line3"
	trimmed := trimLeadingSpacePerLine(norm)
	if got := mapLeadingTrimmedToNorm(norm, trimmed, 6); got != 12 {
		t.Errorf("pos=6 (line2 start): want 12, got %d", got)
	}
	if got := mapLeadingTrimmedToNorm(norm, trimmed, 8); got != 14 {
		t.Errorf("pos=8 (line2 mid): want 14, got %d", got)
	}
}

func TestMapLeadingTrimmedToNorm_NoLeadingWhitespace(t *testing.T) {
	norm := "no indent here"
	trimmed := trimLeadingSpacePerLine(norm)
	for pos := 0; pos <= len(trimmed); pos++ {
		if got := mapLeadingTrimmedToNorm(norm, trimmed, pos); got != pos {
			t.Errorf("pos=%d: want %d, got %d", pos, pos, got)
		}
	}
}

func TestMapLeadingTrimmedToNorm(t *testing.T) {
	norm := "   line1\n   line2\nline3"
	trimmed := "line1\nline2\nline3"
	if got := mapLeadingTrimmedToNorm(norm, trimmed, 0); got != 3 {
		t.Errorf("pos=0: want 3, got %d", got)
	}
	if got := mapLeadingTrimmedToNorm(norm, trimmed, 6); got != 12 {
		t.Errorf("pos=6: want 12, got %d", got)
	}
	if got := mapLeadingTrimmedToNorm(norm, trimmed, 12); got != 18 {
		t.Errorf("pos=12: want 18, got %d", got)
	}
}

// ---------------------------------------------------------------------------
// fuzzyFind — 各策略匹配验证
// ---------------------------------------------------------------------------

func TestFuzzyFind_ExactMatch(t *testing.T) {
	haystack := "aaa\nbbb\nccc\n"
	needle := "bbb\nccc\n"
	m, _, ok := fuzzyFind(haystack, needle)
	if !ok {
		t.Fatal("expected match")
	}
	if haystack[m.Start:m.End] != needle {
		t.Errorf("got %q, want %q", haystack[m.Start:m.End], needle)
	}
}

func TestFuzzyFind_NoMatch(t *testing.T) {
	_, _, ok := fuzzyFind("aaa\nbbb\nccc\n", "xyz")
	if ok {
		t.Fatal("expected no match")
	}
}

func TestFuzzyFind_EmptyStrings(t *testing.T) {
	_, _, ok := fuzzyFind("", "")
	if !ok {
		t.Fatal("expected match for empty strings")
	}
}

func TestFuzzyFind_CRLF(t *testing.T) {
	haystack := "line1\r\nline2\r\nline3"
	needle := "line2\nline3"
	m, _, ok := fuzzyFind(haystack, needle)
	if !ok {
		t.Fatal("CRLF match failed")
	}
	if haystack[m.Start:m.End] != "line2\r\nline3" {
		t.Errorf("got %q", haystack[m.Start:m.End])
	}
}

func TestFuzzyFind_TrailingWhitespace(t *testing.T) {
	haystack := "hello   \nworld   \n"
	needle := "hello\nworld"
	m, _, ok := fuzzyFind(haystack, needle)
	if !ok {
		t.Fatal("trailing whitespace match failed")
	}
	if m.Strategy != "trailing-ws" {
		t.Errorf("strategy: %q", m.Strategy)
	}
}

func TestFuzzyFind_LeadingWhitespacePerLine(t *testing.T) {
	haystack := "    func main() {\n        fmt.Println(\"hello\")\n    }\n"
	needle := "  func main() {\n    fmt.Println(\"hello\")\n  }"
	match, _, ok := fuzzyFind(haystack, needle)
	if !ok {
		t.Fatal("expected match with leading whitespace trim")
	}
	if match.Strategy != "leading-ws-per-line" {
		t.Errorf("expected leading-ws-per-line, got %q", match.Strategy)
	}
	got := haystack[match.Start:match.End]
	want := "func main() {\n        fmt.Println(\"hello\")\n    }"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestFuzzyFind_LeadingWhitespacePerLine_WithInternalSpaces(t *testing.T) {
	haystack := "    hello world\n    foo bar"
	needle := "  hello world\n  foo bar"
	m, _, ok := fuzzyFind(haystack, needle)
	if !ok {
		t.Fatal("match failed")
	}
	got := haystack[m.Start:m.End]
	// leading-ws-per-line: match starts at first non-ws char of first line
	want := "hello world\n    foo bar"
	if got != want {
		t.Errorf("match range wrong: got %q, want %q", got, want)
	}
}

func TestFuzzyFind_TabToSpaces(t *testing.T) {
	haystack := "result := strings.Split(line, \"\t\")\n"
	needle := "result := strings.Split(line, \"    \")\n"
	match, _, ok := fuzzyFind(haystack, needle)
	if !ok {
		t.Fatal("expected match with tab normalization")
	}
	if match.Strategy != "tab-normalized" && match.Strategy != "space-runs" {
		t.Errorf("unexpected strategy %q", match.Strategy)
	}
}

func TestFuzzyFind_InteriorSpaceCount(t *testing.T) {
	haystack := "    margin: 0;\n    padding:  8px;\n"
	needle := "margin:  0;\npadding: 8px;"
	m, tried, ok := fuzzyFind(haystack, needle)
	if !ok {
		t.Fatalf("interior space count should match, tried=%v", tried)
	}
	got := haystack[m.Start:m.End]
	if !strings.Contains(got, "margin: 0;") || !strings.Contains(got, "padding:  8px;") {
		t.Fatalf("wrong span %q strategy=%s", got, m.Strategy)
	}
}

func TestFuzzyFind_TabVsSpacesInterior(t *testing.T) {
	haystack := "foo\t=\tbar\n"
	needle := "foo = bar\n"
	m, tried, ok := fuzzyFind(haystack, needle)
	if !ok {
		t.Fatalf("tab vs spaces should match, tried=%v", tried)
	}
	if haystack[m.Start:m.End] != "foo\t=\tbar\n" {
		t.Fatalf("got %q strategy=%s", haystack[m.Start:m.End], m.Strategy)
	}
}

func TestFuzzyFind_NBSP(t *testing.T) {
	haystack := "hello\u00a0world\n"
	needle := "hello world\n"
	m, tried, ok := fuzzyFind(haystack, needle)
	if !ok {
		t.Fatalf("NBSP should match regular space, tried=%v", tried)
	}
	if !strings.Contains(haystack[m.Start:m.End], "hello") {
		t.Fatalf("bad span %q", haystack[m.Start:m.End])
	}
}

func TestFuzzyFind_SpaceRunsAmbiguousSkipped(t *testing.T) {
	// Two regions collapse to the same key — must not silently pick the wrong one.
	haystack := "a  b\nx\na b\n"
	needle := "a   b"
	_, _, ok := fuzzyFind(haystack, needle)
	// Either no match, or exact unique if somehow only one — both regions are "a b" collapsed.
	// Ambiguous → strategy should refuse; no unique exact either.
	if ok {
		// If it matches, must be unique exact in original — "a   b" isn't in file.
		t.Fatal("ambiguous collapsed whitespace should not match")
	}
}

func TestEditTool_InteriorWhitespaceMismatch(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x.css")
	os.WriteFile(path, []byte("body {\n  margin: 0;\n  padding: 0;\n}\n"), 0o644)
	args, _ := json.Marshal(map[string]string{
		"path":       "x.css",
		"old_string": "body {\n  margin:  0;\n  padding:  0;\n}",
		"new_string": "body {\n  margin: 8px;\n  padding: 8px;\n}",
	})
	_, err := EditTool{}.Execute(context.Background(), args, editToolContext(dir))
	if err != nil {
		t.Fatalf("expected fuzzy interior-ws match: %v", err)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "margin: 8px;") {
		t.Fatalf("not applied: %s", data)
	}
}

func TestFuzzyFind_TrailingNewlineFlexible(t *testing.T) {
	// Needle longer by a trailing newline than file block.
	haystack := "alpha\nbeta\ngamma"
	needle := "alpha\nbeta\ngamma\n"
	m, tried, ok := fuzzyFind(haystack, needle)
	if !ok {
		t.Fatalf("trailing newline flexibility failed, tried=%v", tried)
	}
	if haystack[m.Start:m.End] != "alpha\nbeta\ngamma" {
		t.Fatalf("bad span %q tried=%v", haystack[m.Start:m.End], tried)
	}
}

func TestFuzzyFind_CurlyQuotes(t *testing.T) {
	haystack := "say \"hello\"\n"
	needle := "say \u201chello\u201d\n" // curly double quotes
	m, tried, ok := fuzzyFind(haystack, needle)
	if !ok {
		t.Fatalf("curly quotes should match, tried=%v", tried)
	}
	if haystack[m.Start:m.End] != "say \"hello\"\n" {
		t.Fatalf("got %q strategy=%s", haystack[m.Start:m.End], m.Strategy)
	}
}

func TestFuzzyFind_SimilarityTypo(t *testing.T) {
	haystack := "function greetUser() {\n  return 'hi';\n}\n"
	// one-char typo in identifier + different quotes already covered; use small typo in string
	needle := "function greetUser() {\n  return 'hii';\n}"
	m, tried, ok := fuzzyFind(haystack, needle)
	if !ok {
		t.Fatalf("high similarity should match minor typo, tried=%v", tried)
	}
	got := haystack[m.Start:m.End]
	if !strings.Contains(got, "greetUser") || !strings.Contains(got, "return 'hi';") {
		t.Fatalf("wrong span %q strategy=%s", got, m.Strategy)
	}
}

func TestFuzzyFind_SimilarityTooLowRejected(t *testing.T) {
	haystack := "function greetUser() {\n  return 'hi';\n}\n"
	needle := "class CompletelyDifferent {\n  void run() {}\n}"
	_, _, ok := fuzzyFind(haystack, needle)
	if ok {
		t.Fatal("low similarity must not match")
	}
}

func TestEditTool_AutoLineFallback(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.txt")
	os.WriteFile(path, []byte("keep\nline-AAA\nline-BBB\nline-CCC\nkeep2\n"), 0o644)
	// old_string is close to lines 2-4 but not exact (extra words) — force similarity/line fallback
	args, _ := json.Marshal(map[string]interface{}{
		"path":       "a.txt",
		"old_string": "line-AAA X\nline-BBB Y\nline-CCC Z",
		"new_string": "REPLACED\n",
	})
	result, err := EditTool{}.Execute(context.Background(), args, editToolContext(dir))
	if err != nil {
		t.Fatalf("expected auto line fallback: %v", err)
	}
	data, _ := os.ReadFile(path)
	if want := "keep\nREPLACED\nkeep2\n"; string(data) != want {
		t.Fatalf("got %q want %q output=%q", string(data), want, result.Output)
	}
	if !strings.Contains(result.Output, "回退") && !strings.Contains(result.Output, "similarity") && !strings.Contains(result.Output, "行") {
		t.Fatalf("output should mention fallback/similarity: %q", result.Output)
	}
}

func TestFuzzyFind_TabNormalization(t *testing.T) {
	haystack := "\tif true {\n\t\treturn\n\t}"
	needle := "    if true {\n        return\n    }"
	_, _, ok := fuzzyFind(haystack, needle)
	if !ok {
		t.Fatal("tab normalization match failed")
	}
	// May match via leading-ws-per-line or tab-normalized — both are correct
}

func TestFuzzyFind_FullNormalization(t *testing.T) {
	haystack := "\t\tfunc hello() {\n\t\t\treturn\n\t\t}"
	needle := "    func hello() {\n        return\n    }"
	_, _, ok := fuzzyFind(haystack, needle)
	if !ok {
		t.Fatal("full normalization match failed")
	}
}

// ---------------------------------------------------------------------------
// Other mapping helpers
// ---------------------------------------------------------------------------

func TestTrimTrailingPerLine(t *testing.T) {
	got := trimTrailingPerLine("hello   \nworld\t \nfoo\n")
	want := "hello\nworld\nfoo\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestMapCRLFRange(t *testing.T) {
	orig := "line1\r\nline2\r\nline3\r\n"
	start, end := mapCRLFRange(orig, 6, 12)
	if got := orig[start:end]; got != "line2\r\n" {
		t.Errorf("got %q, want %q", got, "line2\r\n")
	}
}

func TestMapTrimmedToNorm(t *testing.T) {
	norm := "line1   \nline2   \nline3"
	trimmed := "line1\nline2\nline3"
	if got := mapTrimmedToNorm(norm, trimmed, 6); got != 9 {
		t.Errorf("pos=6: want 9, got %d", got)
	}
	if got := mapTrimmedToNorm(norm, trimmed, 11); got != 17 {
		t.Errorf("pos=11: want 17, got %d", got)
	}
}

func TestMapTabsToNorm(t *testing.T) {
	lead := "\tfunc\t{\n"
	tabNorm := "    func    {\n"
	if got := mapTabsToNorm(lead, tabNorm, 0); got != 0 {
		t.Errorf("pos=0: want 0, got %d", got)
	}
	if got := mapTabsToNorm(lead, tabNorm, 4); got != 1 {
		t.Errorf("pos=4: want 1, got %d", got)
	}
	if got := mapTabsToNorm(lead, tabNorm, 8); got != 5 {
		t.Errorf("pos=8: want 5, got %d", got)
	}
}

// ---------------------------------------------------------------------------
// EditTool integration tests
// ---------------------------------------------------------------------------

func editToolContext(dir string) Context {
	return Context{SessionDir: dir, ProjectDir: dir}
}

func containsStr(s, substr string) bool {
	return strings.Contains(s, substr)
}

func TestEditTool_CRLFMatching(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	os.WriteFile(path, []byte("line1\r\nline2\r\nline3\r\n"), 0o644)
	args, _ := json.Marshal(map[string]string{
		"path": "test.txt", "old_string": "line1\nline2\n", "new_string": "replaced\n",
	})
	result, err := EditTool{}.Execute(context.Background(), args, editToolContext(dir))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	_ = result
	data, _ := os.ReadFile(path)
	if want := "replaced\nline3\r\n"; string(data) != want {
		t.Errorf("got %q, want %q", string(data), want)
	}
}

func TestEditTool_TrailingWhitespaceMatching(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.go")
	os.WriteFile(path, []byte("func main() {   \n\tfmt.Println(\"hi\")   \n}   \n"), 0o644)
	args, _ := json.Marshal(map[string]string{
		"path": "test.go", "old_string": "func main() {\n\tfmt.Println(\"hi\")\n}", "new_string": "func main() {}\n",
	})
	_, err := EditTool{}.Execute(context.Background(), args, editToolContext(dir))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestEditTool_LeadingWhitespaceMatching(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.go")
	os.WriteFile(path, []byte("    func main() {\n        fmt.Println(\"hi\")\n    }\n"), 0o644)
	args, _ := json.Marshal(map[string]string{
		"path": "test.go", "old_string": "  func main() {\n    fmt.Println(\"hi\")\n  }", "new_string": "func main() {}\n",
	})
	_, err := EditTool{}.Execute(context.Background(), args, editToolContext(dir))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestEditTool_ExactMatchPreferred(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	os.WriteFile(path, []byte("aaa\nbbb\nccc\n"), 0o644)
	args, _ := json.Marshal(map[string]string{
		"path": "test.txt", "old_string": "aaa\nbbb\n", "new_string": "replaced\n",
	})
	result, err := EditTool{}.Execute(context.Background(), args, editToolContext(dir))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !containsStr(result.Output, "已替换") {
		t.Errorf("expected exact match output, got: %s", result.Output)
	}
}

func TestEditTool_NoMatch(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	os.WriteFile(path, []byte("hello world"), 0o644)
	args, _ := json.Marshal(map[string]string{
		"path": "test.txt", "old_string": "not found", "new_string": "replacement",
	})
	_, err := EditTool{}.Execute(context.Background(), args, editToolContext(dir))
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestEditTool_ReplaceAllMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	os.WriteFile(path, []byte("hello world 123 foo 456"), 0o644)
	args, _ := json.Marshal(map[string]interface{}{
		"path": "test.txt", "old_string": "123", "new_string": "REPLACED", "replace_all": true,
	})
	_, err := EditTool{}.Execute(context.Background(), args, editToolContext(dir))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	data, _ := os.ReadFile(path)
	if want := "hello world REPLACED foo 456"; string(data) != want {
		t.Errorf("got %q, want %q", string(data), want)
	}
}

func TestEditTool_LineRangeMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	os.WriteFile(path, []byte("line1\nline2\nline3\nline4\n"), 0o644)
	args, _ := json.Marshal(map[string]interface{}{
		"path": "test.txt", "new_string": "REPLACED\n", "start_line": 2, "end_line": 3,
	})
	_, err := EditTool{}.Execute(context.Background(), args, editToolContext(dir))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	data, _ := os.ReadFile(path)
	if want := "line1\nREPLACED\nline4\n"; string(data) != want {
		t.Errorf("got %q, want %q", string(data), want)
	}
}

func TestEditTool_StringLineNumbers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	os.WriteFile(path, []byte("line1\nline2\nline3\nline4\n"), 0o644)
	args, _ := json.Marshal(map[string]interface{}{
		"path": "test.txt", "new_string": "REPLACED\n", "start_line": "2", "end_line": "3",
	})
	_, err := EditTool{}.Execute(context.Background(), args, editToolContext(dir))
	if err != nil {
		t.Fatalf("string start_line/end_line should be accepted: %v", err)
	}
	data, _ := os.ReadFile(path)
	if want := "line1\nREPLACED\nline4\n"; string(data) != want {
		t.Errorf("got %q, want %q", string(data), want)
	}
}

func TestEditTool_OldStringPreferredOverLineRange(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	// old_string matches "target"; line range 1-2 would replace something else if preferred wrongly.
	os.WriteFile(path, []byte("keep\ntarget\nkeep2\n"), 0o644)
	args, _ := json.Marshal(map[string]interface{}{
		"path": "test.txt", "old_string": "target", "new_string": "FOUND",
		"start_line": 1, "end_line": 2,
	})
	result, err := EditTool{}.Execute(context.Background(), args, editToolContext(dir))
	if err != nil {
		t.Fatalf("should prefer old_string, got error: %v", err)
	}
	data, _ := os.ReadFile(path)
	if want := "keep\nFOUND\nkeep2\n"; string(data) != want {
		t.Errorf("got %q, want %q (old_string priority)", string(data), want)
	}
	if strings.Contains(result.Output, "回退") {
		t.Fatalf("should not fall back to line range when old_string matches: %q", result.Output)
	}
}

func TestEditTool_FallbackToLineRangeWhenOldStringMissing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	os.WriteFile(path, []byte("line1\nline2\nline3\n"), 0o644)
	args, _ := json.Marshal(map[string]interface{}{
		"path": "test.txt", "old_string": "no-such-text", "new_string": "REPLACED\n",
		"start_line": 2, "end_line": 2,
	})
	result, err := EditTool{}.Execute(context.Background(), args, editToolContext(dir))
	if err != nil {
		t.Fatalf("should fall back to line range, got error: %v", err)
	}
	data, _ := os.ReadFile(path)
	if want := "line1\nREPLACED\nline3\n"; string(data) != want {
		t.Errorf("got %q, want %q", string(data), want)
	}
	if !strings.Contains(result.Output, "行") {
		t.Fatalf("output should mention line fallback, got %q", result.Output)
	}
}

func TestEditTool_FallbackToLineRangeWhenOldStringAmbiguous(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	os.WriteFile(path, []byte("x\ndup\ny\ndup\nz\n"), 0o644)
	args, _ := json.Marshal(map[string]interface{}{
		"path": "test.txt", "old_string": "dup", "new_string": "ONLY\n",
		"start_line": 4, "end_line": 4,
	})
	_, err := EditTool{}.Execute(context.Background(), args, editToolContext(dir))
	if err != nil {
		t.Fatalf("ambiguous old_string should fall back to line range: %v", err)
	}
	data, _ := os.ReadFile(path)
	if want := "x\ndup\ny\nONLY\nz\n"; string(data) != want {
		t.Errorf("got %q, want %q", string(data), want)
	}
}

func TestEditTool_OldStringWithReadToolLineNumbers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "clock.html")
	content := `<!DOCTYPE html>
<html lang="zh-CN">
<head>
  <meta charset="UTF-8" />
  <title>时钟</title>
  <style>
    body {
      margin: 0;
      padding: 0;
      min-height: 100vh;
      display: flex;
      align-items: center;
      justify-content: center;
    }
  </style>
</head>
</html>
`
	os.WriteFile(path, []byte(content), 0o644)

	// Mimic ReadTool output format: "%6d\t%s" — models often paste this into old_string.
	old := "     7\t    body {\n     8\t      margin: 0;\n     9\t      padding: 0;\n    10\t      min-height: 100vh;\n    11\t      display: flex;\n    12\t      align-items: center;"
	args, _ := json.Marshal(map[string]interface{}{
		"path": "clock.html", "old_string": old,
		"new_string": "    body {\n      margin: 0;\n      padding: 8px;\n      min-height: 100vh;\n      display: flex;\n      align-items: center;",
	})
	result, err := EditTool{}.Execute(context.Background(), args, editToolContext(dir))
	if err != nil {
		t.Fatalf("should match after stripping read-tool line numbers, got: %v", err)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "padding: 8px;") {
		t.Fatalf("edit did not apply, output=%q file=%q", result.Output, string(data))
	}
}

func TestFuzzyFind_StripReadToolLineNumbers(t *testing.T) {
	haystack := "    body {\n      margin: 0;\n      padding: 0;\n"
	needle := "     1\t    body {\n     2\t      margin: 0;\n     3\t      padding: 0;\n"
	match, tried, ok := fuzzyFind(haystack, needle)
	if !ok {
		t.Fatalf("expected match, tried=%v", tried)
	}
	if match.Start != 0 || match.End != len(haystack) {
		got := haystack[match.Start:match.End]
		if !strings.Contains(got, "body {") || !strings.Contains(got, "padding: 0;") {
			t.Fatalf("unexpected range %q strategy=%s tried=%v", got, match.Strategy, tried)
		}
	}
}

// ---------------------------------------------------------------------------
// Similarity-scan reuse (perf fix) — matchBySimilarity/findAutoLineRange used
// to each run their own full O(lines × needle²) sliding-window scan even
// though a failed strategy-13 match and the auto-line-range fallback that
// follows it always operate on the same haystack/needle. fuzzyFindCore now
// runs that scan once and hands it to resolveAutoLineRange instead of the
// caller re-scanning from scratch.
// ---------------------------------------------------------------------------

func TestFuzzyFindCore_NoScanWhenEarlyStrategyMatches(t *testing.T) {
	haystack := "abc\nxyz\n"
	needle := "xyz"
	_, _, ok, _, scanOK := fuzzyFindCore(haystack, needle)
	if !ok {
		t.Fatal("expected exact match to succeed")
	}
	if scanOK {
		t.Fatal("expected no similarity scan to run when an earlier, cheaper strategy already matched")
	}
}

func TestFuzzyFindCore_ReusedScanMatchesFreshScan(t *testing.T) {
	haystack := "keep\nline-AAA\nline-BBB\nline-CCC\nkeep2\n"
	needle := "line-AAA X\nline-BBB Y\nline-CCC Z"

	_, _, ok, scan, scanOK := fuzzyFindCore(haystack, needle)
	if ok {
		t.Fatal("expected strategy 13 to reject this needle (below similarityAcceptScore)")
	}
	if !scanOK {
		t.Fatal("expected fuzzyFindCore to have run the similarity scan (strategy 13 reached)")
	}

	sl, el, score, arOk := resolveAutoLineRange(haystack, needle, scan, scanOK)
	if !arOk {
		t.Fatal("expected auto-line-range to accept using the reused scan")
	}

	freshSl, freshEl, freshScore, freshOk := findAutoLineRange(haystack, needle)
	if sl != freshSl || el != freshEl || score != freshScore || arOk != freshOk {
		t.Fatalf("reused-scan result (%d,%d,%.4f,%v) != independently-recomputed result (%d,%d,%.4f,%v)",
			sl, el, score, arOk, freshSl, freshEl, freshScore, freshOk)
	}
}

func TestEditTool_CombinedFuzzy_TrailingAndLeading(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	os.WriteFile(path, []byte("hello   \n    world\n"), 0o644)
	args, _ := json.Marshal(map[string]string{
		"path": "test.txt", "old_string": "hello\nworld", "new_string": "replaced\n",
	})
	_, err := EditTool{}.Execute(context.Background(), args, editToolContext(dir))
	if err != nil {
		t.Fatalf("expected success with combined fuzzy, got error: %v", err)
	}
}

func TestEditTool_CombinedFuzzy_TabsAndIndentation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.go")
	os.WriteFile(path, []byte("func main() {\n\tfmt.Println(\"hi\")\n}\n"), 0o644)
	args, _ := json.Marshal(map[string]string{
		"path": "test.go", "old_string": "  func main() {\n    fmt.Println(\"hi\")\n  }", "new_string": "func main() {}\n",
	})
	_, err := EditTool{}.Execute(context.Background(), args, editToolContext(dir))
	if err != nil {
		t.Fatalf("expected success, got error: %v", err)
	}
}

// ---------------------------------------------------------------------------
// Symbol-based targeting tests
// ---------------------------------------------------------------------------

func TestEditTool_SymbolTargeting(t *testing.T) {
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "main.go")
	content := `package main

func greet() string {
	return "hello"
}

func main() {
	fmt.Println(greet())
}
`
	os.WriteFile(srcPath, []byte(content), 0o644)

	// Set up callgraph store with a node for "greet"
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()
	store := callgraph.NewStore(database)
	_, err = store.UpsertNode(callgraph.CallNode{
		Directory: dir,
		Package:   "main",
		Symbol:    "greet",
		FilePath:  "main.go",
		Line:      3,
		Kind:      callgraph.KindFunction,
	})
	if err != nil {
		t.Fatalf("upsert node: %v", err)
	}

	tool := NewEditTool(store)
	tctx := Context{SessionDir: dir, ProjectDir: dir}
	args, _ := json.Marshal(map[string]interface{}{
		"path":       "main.go",
		"symbol":     "greet",
		"old_string": `return "hello"`,
		"new_string": `return "world"`,
	})
	result, err := tool.Execute(context.Background(), args, tctx)
	if err != nil {
		t.Fatalf("expected success: %v", err)
	}
	data, _ := os.ReadFile(srcPath)
	if !strings.Contains(string(data), `return "world"`) {
		t.Fatalf("edit not applied: %s", data)
	}
	if !containsStr(result.Output, "符号") {
		t.Errorf("output should mention symbol, got: %s", result.Output)
	}
}

func TestEditTool_SymbolTargeting_FullBody(t *testing.T) {
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "main.go")
	content := `package main

func greet() string {
	return "hello"
}

func main() {
	fmt.Println(greet())
}
`
	os.WriteFile(srcPath, []byte(content), 0o644)

	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()
	store := callgraph.NewStore(database)
	_, err = store.UpsertNode(callgraph.CallNode{
		Directory: dir,
		Package:   "main",
		Symbol:    "greet",
		FilePath:  "main.go",
		Line:      3,
		Kind:      callgraph.KindFunction,
	})
	if err != nil {
		t.Fatalf("upsert node: %v", err)
	}

	tool := NewEditTool(store)
	tctx := Context{SessionDir: dir, ProjectDir: dir}
	// Replace the whole symbol body without old_string
	args, _ := json.Marshal(map[string]interface{}{
		"path":   "main.go",
		"symbol": "greet",
		"new_string": `func greet() string {
	return "hi there"
}`,
	})
	_, err = tool.Execute(context.Background(), args, tctx)
	if err != nil {
		t.Fatalf("expected success: %v", err)
	}
	data, _ := os.ReadFile(srcPath)
	if !strings.Contains(string(data), `return "hi there"`) {
		t.Fatalf("edit not applied: %s", data)
	}
}

func TestEditTool_SymbolNotFound(t *testing.T) {
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "main.go")
	os.WriteFile(srcPath, []byte("package main\n"), 0o644)

	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()
	store := callgraph.NewStore(database)

	tool := NewEditTool(store)
	tctx := Context{SessionDir: dir, ProjectDir: dir}
	args, _ := json.Marshal(map[string]interface{}{
		"path":       "main.go",
		"symbol":     "NonExistent",
		"new_string": "whatever",
	})
	_, err = tool.Execute(context.Background(), args, tctx)
	if err == nil {
		t.Fatal("expected error for missing symbol")
	}
	if !strings.Contains(err.Error(), "未找到") {
		t.Errorf("expected 'not found' error, got: %v", err)
	}
}

// ---------------------------------------------------------------------------
// Symbol targeting with EndLine (from callgraph)
// ---------------------------------------------------------------------------

func TestEditTool_SymbolTargeting_WithEndLine(t *testing.T) {
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "main.go")
	content := `package main

func greet() string {
	return "hello"
}

func main() {
	fmt.Println(greet())
}
`
	os.WriteFile(srcPath, []byte(content), 0o644)

	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()
	store := callgraph.NewStore(database)
	// Use EndLine to precisely define the symbol region (line 3-5)
	_, err = store.UpsertNode(callgraph.CallNode{
		Directory: dir,
		Package:   "main",
		Symbol:    "greet",
		FilePath:  "main.go",
		Line:      3,
		EndLine:   5,
		Kind:      callgraph.KindFunction,
	})
	if err != nil {
		t.Fatalf("upsert node: %v", err)
	}

	tool := NewEditTool(store)
	tctx := Context{SessionDir: dir, ProjectDir: dir}
	// Replace whole function body using EndLine-based region
	args, _ := json.Marshal(map[string]interface{}{
		"path":   "main.go",
		"symbol": "greet",
		"new_string": `func greet() string {
	return "world"
}`,
	})
	_, err = tool.Execute(context.Background(), args, tctx)
	if err != nil {
		t.Fatalf("expected success: %v", err)
	}
	data, _ := os.ReadFile(srcPath)
	if !strings.Contains(string(data), `return "world"`) {
		t.Fatalf("edit not applied: %s", data)
	}
}

func TestEditTool_SymbolTargeting_EndLineFallback(t *testing.T) {
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "main.go")
	content := `package main

func greet() string {
	return "hello"
}

func main() {
	fmt.Println(greet())
}
`
	os.WriteFile(srcPath, []byte(content), 0o644)

	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()
	store := callgraph.NewStore(database)
	// No EndLine — should fallback to brace matching
	_, err = store.UpsertNode(callgraph.CallNode{
		Directory: dir,
		Package:   "main",
		Symbol:    "greet",
		FilePath:  "main.go",
		Line:      3,
		Kind:      callgraph.KindFunction,
	})
	if err != nil {
		t.Fatalf("upsert node: %v", err)
	}

	tool := NewEditTool(store)
	tctx := Context{SessionDir: dir, ProjectDir: dir}
	args, _ := json.Marshal(map[string]interface{}{
		"path":   "main.go",
		"symbol": "greet",
		"new_string": `func greet() string {
	return "hi"
}`,
	})
	_, err = tool.Execute(context.Background(), args, tctx)
	if err != nil {
		t.Fatalf("expected success with fallback: %v", err)
	}
	data, _ := os.ReadFile(srcPath)
	if !strings.Contains(string(data), `return "hi"`) {
		t.Fatalf("edit not applied: %s", data)
	}
}

// ---------------------------------------------------------------------------
// findSymbolRegion — braces in strings/comments
// ---------------------------------------------------------------------------

func TestFindSymbolRegion_BraceInString(t *testing.T) {
	// Function with a string literal containing { }
	content := "func hello() {\n\tmsg := \"use {braces} here\"\n\treturn msg\n}\n"
	start, end := findSymbolRegion(content, 1)
	got := strings.TrimSpace(content[start:end])
	want := "func hello() {\n\tmsg := \"use {braces} here\"\n\treturn msg\n}"
	if got != want {
		t.Errorf("brace-in-string:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestFindSymbolRegion_BraceInComment(t *testing.T) {
	// Function with a line comment containing {
	content := "func hello() {\n\t// this has { braces\n\treturn nil\n}\n"
	start, end := findSymbolRegion(content, 1)
	got := strings.TrimSpace(content[start:end])
	want := "func hello() {\n\t// this has { braces\n\treturn nil\n}"
	if got != want {
		t.Errorf("brace-in-comment:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestFindSymbolRegion_BraceInMultiLineComment(t *testing.T) {
	// Function with a block comment containing {
	content := "func hello() {\n\t/* multi\n\t   { brace */\n\treturn nil\n}\n"
	start, end := findSymbolRegion(content, 1)
	got := strings.TrimSpace(content[start:end])
	want := "func hello() {\n\t/* multi\n\t   { brace */\n\treturn nil\n}"
	if got != want {
		t.Errorf("brace-in-block-comment:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

// ---------------------------------------------------------------------------
// containsRealBrace
// ---------------------------------------------------------------------------

func TestContainsRealBrace(t *testing.T) {
	tests := []struct {
		line   string
		target byte
		want   bool
	}{
		{"func hello() {", '{', true},
		{"return \"}\"", '{', false},
		{"s := `use {`", '{', false},
		{"// comment { here", '{', false},
		{"return \"}\"", '}', false}, // } is inside a string literal
		{"return nil}", '}', true},   // } is real
		{"x := 1 // end }", '}', false},
		{`x := "hello"`, '"', false},                       // " starts a string, never "real"
		{"func()", '{', false},                             // no brace
		{"fmt.Println(\"{a}\") + func() {}", '{', true},    // { inside string is skipped, outer { is real
		{"s := \"hello\" // comment { done }", '}', false}, // } in comment
	}
	for _, tt := range tests {
		got := containsRealBrace(tt.line, tt.target)
		if got != tt.want {
			t.Errorf("containsRealBrace(%q, %c) = %v, want %v", tt.line, tt.target, got, tt.want)
		}
	}
}

// ---------------------------------------------------------------------------
// lineToByteOffset
// ---------------------------------------------------------------------------

func TestLineToByteOffset(t *testing.T) {
	content := "line1\nline2\nline3\n"
	tests := []struct {
		line int
		want int
	}{
		{1, 0},
		{2, 6},  // after "line1\n"
		{3, 12}, // after "line1\nline2\n"
	}
	for _, tt := range tests {
		got := lineToByteOffset(content, tt.line)
		if got != tt.want {
			t.Errorf("lineToByteOffset(%d) = %d, want %d", tt.line, got, tt.want)
		}
	}
}
