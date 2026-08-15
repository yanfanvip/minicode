package tool

import (
	"encoding/json"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/askuser"
)

func mustJSONRaw(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseOptions_ObjectArray(t *testing.T) {
	raw := mustJSONRaw(t, []map[string]string{
		{"id": "redis", "label": "Redis", "description": "fast"},
		{"id": "memcached", "label": "Memcached"},
	})
	opts, err := parseOptions(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(opts) != 2 {
		t.Fatalf("expected 2 options, got %d", len(opts))
	}
	if opts[0].ID != "redis" || opts[0].Label != "Redis" || opts[0].Description != "fast" {
		t.Errorf("option 0 mismatch: %+v", opts[0])
	}
	if opts[1].ID != "memcached" || opts[1].Label != "Memcached" {
		t.Errorf("option 1 mismatch: %+v", opts[1])
	}
}

func TestParseOptions_StringArray(t *testing.T) {
	raw := mustJSONRaw(t, []string{
		"redis: Redis - fast and stable",
		"memc: Memcached - lightweight",
	})
	opts, err := parseOptions(raw)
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

func TestParseOptions_StringNoDescription(t *testing.T) {
	raw := mustJSONRaw(t, []string{"redis: Redis", "memc: Memcached"})
	opts, err := parseOptions(raw)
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

func TestParseOptions_StringNoColon(t *testing.T) {
	// No colon → treated as label only, id will be empty → error
	raw := mustJSONRaw(t, []string{"Redis", "Memcached"})
	_, err := parseOptions(raw)
	if err == nil {
		t.Fatal("expected error for string without colon")
	}
}

func TestParseOptions_DedupID(t *testing.T) {
	raw := mustJSONRaw(t, []string{
		"opt: Option A",
		"opt: Option B",
	})
	opts, err := parseOptions(raw)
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

func TestParseOptions_Empty(t *testing.T) {
	_, err := parseOptions(json.RawMessage(`[]`))
	if err == nil {
		t.Fatal("expected error for empty options")
	}
}

func TestParseOptions_TooMany(t *testing.T) {
	raw := mustJSONRaw(t, []string{
		"a: A", "b: B", "c: C", "d: D", "e: E", "f: F",
	})
	_, err := parseOptions(raw)
	if err == nil {
		t.Fatal("expected error for >5 options")
	}
}

func TestParseOptions_ObjectAutoFixEmptyLabel(t *testing.T) {
	raw := mustJSONRaw(t, []struct {
		ID    string `json:"id"`
		Label string `json:"label"`
	}{
		{ID: "a", Label: ""},
		{ID: "b", Label: "B"},
	})
	opts, err := parseOptions(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if opts[0].Label != "a" {
		t.Errorf("expected label auto-fixed to 'a', got %q", opts[0].Label)
	}
}

func TestParseOptions_MixedRawJSON(t *testing.T) {
	// Simulate what LLM might produce: a JSON string that's actually a string array
	raw := json.RawMessage(`["a: Alpha - first", "b: Beta - second"]`)
	opts, err := parseOptions(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(opts) != 2 {
		t.Fatalf("expected 2, got %d", len(opts))
	}
	if opts[0].ID != "a" || opts[0].Label != "Alpha" {
		t.Errorf("mismatch: %+v", opts[0])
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

func TestParseOptions_Null(t *testing.T) {
	_, err := parseOptions(json.RawMessage(`null`))
	if err == nil {
		t.Fatal("expected error for null options")
	}
}

// TestParseOptions_DoubleSerializedString verifies that a double-serialized options value
// (where the array is wrapped in an extra JSON string layer) is handled gracefully.
// This happens when some LLMs serialize the array argument as a string rather than a JSON array.
func TestParseOptions_DoubleSerializedString(t *testing.T) {
	// Simulates: options: "[\"a: Alpha - first\", \"b: Beta - second\"]"
	// The outer JSON is {"options": "[...]"} — the value is a string containing array JSON.
	raw := json.RawMessage(`"[\"a: Alpha - first\", \"b: Beta - second\"]"`)
	opts, err := parseOptions(raw)
	if err != nil {
		t.Fatalf("unexpected error for double-serialized string: %v", err)
	}
	if len(opts) != 2 {
		t.Fatalf("expected 2 options, got %d", len(opts))
	}
	if opts[0].ID != "a" || opts[0].Label != "Alpha" {
		t.Errorf("option 0 mismatch: %+v", opts[0])
	}
	if opts[1].ID != "b" || opts[1].Label != "Beta" {
		t.Errorf("option 1 mismatch: %+v", opts[1])
	}
}

func TestParseOptions_DoubleSerializedObjects(t *testing.T) {
	// Double-serialized object array: the array of objects is wrapped in an extra JSON string.
	raw := json.RawMessage(`"[{\"id\":\"redis\",\"label\":\"Redis\"},{\"id\":\"memc\",\"label\":\"Memcached\"}]"`)
	opts, err := parseOptions(raw)
	if err != nil {
		t.Fatalf("unexpected error for double-serialized objects: %v", err)
	}
	if len(opts) != 2 {
		t.Fatalf("expected 2 options, got %d", len(opts))
	}
	if opts[0].ID != "redis" || opts[0].Label != "Redis" {
		t.Errorf("option 0 mismatch: %+v", opts[0])
	}
}

func TestParseOptions_CustomIDRejected(t *testing.T) {
	raw := mustJSONRaw(t, []map[string]string{
		{"id": askuser.CustomOptionID, "label": "Custom"},
		{"id": "b", "label": "B"},
	})
	_, err := parseOptions(raw)
	if err == nil {
		t.Fatal("expected error for reserved custom ID")
	}
}
