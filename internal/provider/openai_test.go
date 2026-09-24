package provider

import (
	"net/http"
	"testing"
)

// TestSetAuthHeaderAddsBearerPrefix covers the common case: a bare API key
// gets the "Bearer " scheme prepended.
func TestSetAuthHeaderAddsBearerPrefix(t *testing.T) {
	p := &OpenAIProvider{apiKey: "sk-abc123"}
	h := http.Header{}
	p.setAuthHeader(h)
	if got := h.Get("Authorization"); got != "Bearer sk-abc123" {
		t.Fatalf("Authorization = %q, want %q", got, "Bearer sk-abc123")
	}
}

// TestSetAuthHeaderPreservesCallerSuppliedScheme covers the vendor case where
// apiKey already contains a full header value (e.g. a custom scheme or a
// caller-supplied "Bearer ..." string) — identified by the presence of a
// space — and must be passed through unmodified rather than double-prefixed.
func TestSetAuthHeaderPreservesCallerSuppliedScheme(t *testing.T) {
	p := &OpenAIProvider{apiKey: "Custom abc123"}
	h := http.Header{}
	p.setAuthHeader(h)
	if got := h.Get("Authorization"); got != "Custom abc123" {
		t.Fatalf("Authorization = %q, want %q", got, "Custom abc123")
	}
}

// TestSetAuthHeaderNoopWhenEmpty covers the no-API-key case: the header must
// not be set at all (not even to an empty value).
func TestSetAuthHeaderNoopWhenEmpty(t *testing.T) {
	p := &OpenAIProvider{apiKey: ""}
	h := http.Header{}
	p.setAuthHeader(h)
	if _, ok := h["Authorization"]; ok {
		t.Fatalf("Authorization header should not be set when apiKey is empty, got %q", h.Get("Authorization"))
	}
}

// TestModelsOpenAIStaticCatalogCachedAcrossModelSwitch guards the caching
// added for the static "openai" catalog in Models(): the annotation work
// (context-window resolution etc.) must be computed once, but the returned
// list still must reflect the CURRENT p.model as Default on every call, with
// exactly one entry marked Default and no stale entries left over from a
// previous p.model value.
func TestModelsOpenAIStaticCatalogCachedAcrossModelSwitch(t *testing.T) {
	if len(OpenAIModels) < 2 {
		t.Fatal("expected at least two static OpenAI models for this test")
	}
	first := OpenAIModels[0].ID
	second := OpenAIModels[1].ID

	p := &OpenAIProvider{id: "openai", model: first}
	list1 := p.Models()
	assertExactlyOneDefault(t, list1, first)

	// Switch the selected model and call Models() again; the cached
	// annotation must not leak a stale Default=true from the first call.
	p.model = second
	list2 := p.Models()
	assertExactlyOneDefault(t, list2, second)

	// The first call's returned slice must also be unaffected by the second
	// call (no shared backing array mutation).
	assertExactlyOneDefault(t, list1, first)
}

func assertExactlyOneDefault(t *testing.T, list []ModelInfo, wantID string) {
	t.Helper()
	defaults := 0
	for _, m := range list {
		if m.Default {
			defaults++
			if m.ID != wantID {
				t.Errorf("unexpected Default model %q, want %q", m.ID, wantID)
			}
		}
	}
	if defaults != 1 {
		t.Errorf("Default count = %d, want 1 (for model %q)", defaults, wantID)
	}
}
