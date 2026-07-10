package tool

import (
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/docindex"
)

func TestExtractVerifyCandidates(t *testing.T) {
	hit := docindex.SearchResult{
		SectionTitle: "PlanContext",
		Labels:       []string{"RunLoop", "compaction"},
		Summary:      "See `internal/agent/loop.go` and PlanContext function.",
	}
	cands := extractVerifyCandidates(hit)
	if len(cands) == 0 {
		t.Fatal("expected candidates")
	}
	found := false
	for _, c := range cands {
		if c == "PlanContext" || c == "internal/agent/loop.go" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected symbol or path in %v", cands)
	}
}

func TestExcerptForHit_UsesSummary(t *testing.T) {
	hit := docindex.SearchResult{Summary: "## Title\n\nBody line one.\nBody line two."}
	ex := excerptForHit(nil, hit, "", 100)
	if ex == "" || !contains(ex, "Body line one") {
		t.Fatalf("unexpected excerpt: %q", ex)
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 || indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
