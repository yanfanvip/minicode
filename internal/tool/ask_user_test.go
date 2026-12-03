package tool

import (
	"encoding/json"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/askuser"
)

func TestParseStringValues_Basic(t *testing.T) {
	strs := []string{
		"redis: Redis - fast and stable",
		"memc: Memcached - lightweight",
	}
	opts, err := parseStringValues(strs)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(opts) != 2 {
		t.Fatalf("expected 2 options, got %d", len(opts))
	}
	if opts[0].ID != "redis" || opts[0].Label != "Redis" || opts[0].Description != "fast and stable" {
		t.Errorf("option 0 mismatch: %+v", opts[0])
	}
	if opts[1].ID != "memc" || opts[1].Label != "Memcached" || opts[1].Description != "lightweight" {
		t.Errorf("option 1 mismatch: %+v", opts[1])
	}
}

func TestParseStringValues_NoDescription(t *testing.T) {
	strs := []string{"redis: Redis", "memc: Memcached"}
	opts, err := parseStringValues(strs)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(opts) != 2 {
		t.Fatalf("expected 2 options, got %d", len(opts))
	}
	if opts[0].Description != "" {
		t.Errorf("expected empty description, got %q", opts[0].Description)
	}
}

func TestParseStringValues_NoColon(t *testing.T) {
	// No colon → auto-generate id from label (graceful fallback)
	strs := []string{"Redis", "Memcached"}
	opts, err := parseStringValues(strs)
	if err != nil {
		t.Fatalf("unexpected error for string without colon: %v", err)
	}
	if len(opts) != 2 {
		t.Fatalf("expected 2 options, got %d", len(opts))
	}
	if opts[0].ID != "redis" {
		t.Errorf("expected id 'redis', got %q", opts[0].ID)
	}
	if opts[0].Label != "Redis" {
		t.Errorf("expected label 'Redis', got %q", opts[0].Label)
	}
	if opts[1].ID != "memcached" {
		t.Errorf("expected id 'memcached', got %q", opts[1].ID)
	}
}

func TestParseStringValues_DedupID(t *testing.T) {
	strs := []string{
		"opt: Option A",
		"opt: Option B",
	}
	opts, err := parseStringValues(strs)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(opts) != 2 {
		t.Fatalf("expected 2 options, got %d", len(opts))
	}
	// Second should be auto-renamed
	if opts[0].ID != "opt" {
		t.Errorf("expected first id 'opt', got %q", opts[0].ID)
	}
	if opts[1].ID != "opt_2" {
		t.Errorf("expected second id 'opt_2', got %q", opts[1].ID)
	}
}

// TestDedupOptions_RenamedIDDoesNotCollideWithLaterLiteral guards against a
// regression where a synthesized fallback id (e.g. "a_2", from a colliding
// "a") was only recorded under its own key going forward — it was never
// cross-checked against a literal id equal to that synthesized value
// appearing *earlier* in the list, letting two options end up sharing the
// same final ID.
func TestDedupOptions_RenamedIDDoesNotCollideWithLaterLiteral(t *testing.T) {
	opts, err := dedupOptions([]askuser.Option{
		{ID: "a_2", Label: "First"},
		{ID: "a", Label: "Second"},
		{ID: "a", Label: "Third"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	seen := make(map[string]bool, len(opts))
	for _, o := range opts {
		if seen[o.ID] {
			t.Fatalf("duplicate option ID %q in result: %+v", o.ID, opts)
		}
		seen[o.ID] = true
	}
	if opts[0].ID != "a_2" || opts[0].Label != "First" {
		t.Errorf("expected first option to keep literal id 'a_2', got %+v", opts[0])
	}
	if opts[1].ID != "a" || opts[1].Label != "Second" {
		t.Errorf("expected second option to get id 'a', got %+v", opts[1])
	}
	if opts[2].Label != "Third" {
		t.Errorf("expected third option label 'Third', got %+v", opts[2])
	}
}

func TestParseStringValues_Empty(t *testing.T) {
	_, err := parseStringValues([]string{})
	if err == nil {
		t.Fatal("expected error for empty options")
	}
}

func TestParseStringValues_TooMany(t *testing.T) {
	strs := []string{
		"a: A", "b: B", "c: C", "d: D", "e: E", "f: F",
	}
	_, err := parseStringValues(strs)
	if err == nil {
		t.Fatal("expected error for >5 options")
	}
}

func TestParseOptionString(t *testing.T) {
	tests := []struct {
		input string
		id    string
		label string
		desc  string
	}{
		{"redis: Redis - fast", "redis", "Redis", "fast"},
		{"redis: Redis", "redis", "Redis", ""},
		{"a: A - B - C", "a", "A", "B - C"}, // only first " - " splits
		{"a:", "a", "a", ""},
	}
	for _, tc := range tests {
		id, label, desc := parseOptionString(tc.input)
		if id != tc.id || label != tc.label || desc != tc.desc {
			t.Errorf("parseOptionString(%q) = (%q, %q, %q), want (%q, %q, %q)",
				tc.input, id, label, desc, tc.id, tc.label, tc.desc)
		}
	}
}

func TestParseStringValues_CustomIDRejected(t *testing.T) {
	strs := []string{
		"__custom__: Custom",
		"b: B",
	}
	_, err := parseStringValues(strs)
	if err == nil {
		t.Fatal("expected error for __custom__ id")
	}
}

func TestParseStringValues_SkipsEmpty(t *testing.T) {
	strs := []string{"a: A", "", "b: B"}
	opts, err := parseStringValues(strs)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(opts) != 2 {
		t.Fatalf("expected 2 options after skipping empty, got %d", len(opts))
	}
}

func TestRecommendedIndexValid(t *testing.T) {
	// Simulate the recommended index validation logic
	opts, err := parseStringValues([]string{"redis: Redis", "memc: Memcached"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Valid index
	idx := 0
	if idx < 0 || idx >= len(opts) {
		t.Fatalf("expected index %d to be valid for %d options", idx, len(opts))
	}
	if opts[idx].ID != "redis" {
		t.Errorf("expected id 'redis' at index 0, got %q", opts[idx].ID)
	}
	// Second index
	idx = 1
	if opts[idx].ID != "memc" {
		t.Errorf("expected id 'memc' at index 1, got %q", opts[idx].ID)
	}
}

func TestRecommendedIndexOutOfRange(t *testing.T) {
	opts, err := parseStringValues([]string{"redis: Redis", "memc: Memcached"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, idx := range []int{-1, 2, 100} {
		if idx >= 0 && idx < len(opts) {
			t.Errorf("index %d should be out of range for %d options", idx, len(opts))
		}
	}
}

func TestRecommendedIndexArgsJSON(t *testing.T) {
	// Verify that recommended is parsed as int from JSON
	raw := `{"question":"test","options":["a: A","b: B"],"recommended":1}`
	var args askUserArgs
	if err := json.Unmarshal([]byte(raw), &args); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if args.Recommended != 1 {
		t.Errorf("expected recommended=1, got %d", args.Recommended)
	}
}

func TestDecodeAskUserArgs_ObjectOptions(t *testing.T) {
	// Regression: models emit object entries despite the string schema; this used
	// to fail with "cannot unmarshal object into Go struct field askUserArgs.options
	// of type string".
	raw := `{"question":"用哪种缓存？","options":[{"id":"redis","title":"Redis","description":"成熟稳定"},{"id":"memc","label":"Memcached","desc":"轻量"}],"recommended":0}`
	args, err := decodeAskUserArgs([]byte(raw))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	opts, err := parseStringValues(args.Options)
	if err != nil {
		t.Fatalf("parse options: %v", err)
	}
	if len(opts) != 2 {
		t.Fatalf("want 2 options, got %d", len(opts))
	}
	if opts[0].ID != "redis" || opts[0].Label != "Redis" || opts[0].Description != "成熟稳定" {
		t.Errorf("opts[0] = %+v", opts[0])
	}
	if opts[1].ID != "memc" || opts[1].Label != "Memcached" || opts[1].Description != "轻量" {
		t.Errorf("opts[1] = %+v", opts[1])
	}
}

func TestDecodeAskUserArgs_MixedOptions(t *testing.T) {
	// Mixed array: one plain string entry + one object entry; object without id
	// gets an auto-derived id from its label.
	raw := `{"question":"q","options":["a: A - da",{"title":"Batch 优先","description":"吞吐高"}],"recommended":1}`
	args, err := decodeAskUserArgs([]byte(raw))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	opts, err := parseStringValues(args.Options)
	if err != nil {
		t.Fatalf("parse options: %v", err)
	}
	if len(opts) != 2 {
		t.Fatalf("want 2 options, got %d", len(opts))
	}
	if opts[1].ID != "batch" || opts[1].Label != "Batch 优先" || opts[1].Description != "吞吐高" {
		t.Errorf("opts[1] = %+v", opts[1])
	}
}

func TestDecodeAskUserArgs_JSONStringArray(t *testing.T) {
	// Regression: some models encode the whole options list as one JSON string
	// ("[\"选1\",\"选2\"]"); this used to fail with "options 应为数组:
	// json: cannot unmarshal string into Go value of type []json.RawMessage".
	raw := `{"question":"q","options":"[\"选1\",\"选2\",\"选3\"]","recommended":1}`
	args, err := decodeAskUserArgs([]byte(raw))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	opts, err := parseStringValues(args.Options)
	if err != nil {
		t.Fatalf("parse options: %v", err)
	}
	if len(opts) != 3 {
		t.Fatalf("want 3 options, got %d: %+v", len(opts), opts)
	}
	if opts[0].Label != "选1" || opts[1].Label != "选2" || opts[2].Label != "选3" {
		t.Errorf("labels = %+v", opts)
	}
}

func TestDecodeAskUserArgs_StringWrappedObjectArray(t *testing.T) {
	// String-wrapped JSON also carries object/nested entries: same flattening.
	raw := `{"question":"q","options":"[{\"id\":\"redis\",\"title\":\"Redis\"},{\"title\":\"Batch 优先\"}]","recommended":0}`
	args, err := decodeAskUserArgs([]byte(raw))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	opts, err := parseStringValues(args.Options)
	if err != nil {
		t.Fatalf("parse options: %v", err)
	}
	if len(opts) != 2 {
		t.Fatalf("want 2 options, got %d", len(opts))
	}
	if opts[0].ID != "redis" || opts[0].Label != "Redis" {
		t.Errorf("opts[0] = %+v", opts[0])
	}
	if opts[1].ID != "batch" || opts[1].Label != "Batch 优先" {
		t.Errorf("opts[1] = %+v", opts[1])
	}
}

func TestDecodeAskUserArgs_TruncatedStringWrapped(t *testing.T) {
	// Outer string closed first, inner array left unclosed: the inner repair
	// closes the bracket so the options still decode.
	raw := `{"question":"q","options":"[\"a: A\",\"b: B"`
	args, err := decodeAskUserArgs([]byte(raw))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(args.Options) != 2 {
		t.Fatalf("want 2 options, got %d: %+v", len(args.Options), args.Options)
	}
}

func TestDecodeAskUserArgs_TruncatedStream(t *testing.T) {
	// A stream cut off mid-payload (server closed before the arguments finished)
	// is repaired by closing the open string/brackets.
	raw := `{"question":"q","options":[{"id":"a","title":"A"},{"id":"b"`
	args, err := decodeAskUserArgs([]byte(raw))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if args.Question != "q" || len(args.Options) != 2 {
		t.Errorf("args = %+v", args)
	}
}

func TestDecodeAskUserArgs_TruncatedInString(t *testing.T) {
	raw := `{"question":"q","options":["a: A","b: B`
	args, err := decodeAskUserArgs([]byte(raw))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(args.Options) != 2 {
		t.Fatalf("want 2 options, got %d", len(args.Options))
	}
}

func TestDecodeAskUserArgs_UnfixableStillErrors(t *testing.T) {
	// Mismatched closers can't be repaired by bracket-closing: report the error.
	if _, err := decodeAskUserArgs([]byte(`{"options":]}`)); err == nil {
		t.Fatal("want error for unfixable input")
	}
}

func TestRepairTruncatedJSON_NoOp(t *testing.T) {
	if _, ok := repairTruncatedJSON([]byte(`{"a":[1,2]}`)); ok {
		t.Error("complete JSON should not be repaired")
	}
}

func TestDecodeAskUserArgs_NestedFlatList(t *testing.T) {
	// Regression: the model wrapped the whole option list in one extra array
	// layer and split each option into alternating bare id/title strings —
	// this used to fail with "options 元素必须是字符串或对象".
	raw := `{"question":"q","options":[["a_only","仅 A：最小修复 - markToolRunning 改用 tc.Input","ab","A+B：后端完整修复 - 叠加 delta 实时回写","abc","A+B+C：全做 - 再加前端渲染","ac","A+C：修复+前端优化 - 不做 delta 回写","c_only","仅 C：只改前端 - 不解决根因"]],"recommended":1}`
	args, err := decodeAskUserArgs([]byte(raw))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	opts, err := parseStringValues(args.Options)
	if err != nil {
		t.Fatalf("parse options: %v", err)
	}
	if len(opts) != 5 {
		t.Fatalf("want 5 options, got %d: %+v", len(opts), opts)
	}
	if opts[0].ID != "a_only" || opts[0].Label != "仅 A：最小修复" || opts[0].Description != "markToolRunning 改用 tc.Input" {
		t.Errorf("opts[0] = %+v", opts[0])
	}
	if opts[1].ID != "ab" || opts[1].Label != "A+B：后端完整修复" || opts[1].Description != "叠加 delta 实时回写" {
		t.Errorf("opts[1] = %+v", opts[1])
	}
	if opts[4].ID != "c_only" || opts[4].Label != "仅 C：只改前端" {
		t.Errorf("opts[4] = %+v", opts[4])
	}
}

func TestDecodeAskUserArgs_FlatIDTitlePairs(t *testing.T) {
	// Same malformed shape without the extra nesting: bare id/title alternating.
	raw := `{"question":"q","options":["a_only","仅 A","ab","A+B"],"recommended":0}`
	args, err := decodeAskUserArgs([]byte(raw))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	opts, err := parseStringValues(args.Options)
	if err != nil {
		t.Fatalf("parse options: %v", err)
	}
	if len(opts) != 2 {
		t.Fatalf("want 2 options, got %d: %+v", len(opts), opts)
	}
	if opts[0].ID != "a_only" || opts[0].Label != "仅 A" || opts[1].ID != "ab" || opts[1].Label != "A+B" {
		t.Errorf("opts = %+v", opts)
	}
}

func TestDecodeAskUserArgs_NestedPairs(t *testing.T) {
	// Each option wrapped in its own two-element [id, title] array.
	raw := `{"question":"q","options":[["a_only","仅 A"],["ab","A+B"]],"recommended":0}`
	args, err := decodeAskUserArgs([]byte(raw))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	opts, err := parseStringValues(args.Options)
	if err != nil {
		t.Fatalf("parse options: %v", err)
	}
	if len(opts) != 2 || opts[0].ID != "a_only" || opts[1].Label != "A+B" {
		t.Fatalf("opts = %+v", opts)
	}
}

func TestPairBareIDTitle_NoFalsePositive(t *testing.T) {
	// Plain word labels: every entry looks like an identifier — never merge.
	words := []string{"Python", "Go", "Rust", "Java"}
	if got := pairBareIDTitle(words); len(got) != 4 {
		t.Errorf("word labels should stay 4 entries, got %v", got)
	}
	// Odd count: pairing would lose an entry — stay unchanged.
	odd := []string{"a_only", "仅 A", "ab"}
	if got := pairBareIDTitle(odd); len(got) != 3 {
		t.Errorf("odd list should stay 3 entries, got %v", got)
	}
	// Already canonical entries: unchanged.
	canonical := []string{"redis: Redis", "memc: Memcached"}
	if got := pairBareIDTitle(canonical); len(got) != 2 || got[0] != "redis: Redis" {
		t.Errorf("canonical list should be untouched, got %v", got)
	}
	// Mixed canonical + bare: ambiguous — stay unchanged.
	mixed := []string{"a_only", "仅 A", "b: B", "c: C"}
	if got := pairBareIDTitle(mixed); len(got) != 4 {
		t.Errorf("mixed list should stay 4 entries, got %v", got)
	}
}
