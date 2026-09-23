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
