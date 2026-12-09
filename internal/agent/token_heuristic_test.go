package agent

import "testing"

// useHeuristicEstimator used to flip the estimator back to the character
// heuristic when a BPE codec was also available. The heuristic is now the
// only estimator (tiktoken-go was removed), so this helper is a no-op kept
// for the existing compaction test call sites. Safe because package tests
// run sequentially without t.Parallel.
func useHeuristicEstimator(t *testing.T) {
	t.Helper()
}

// TestEstimateTextTokens_HeuristicBand asserts the character heuristic lands
// in a plausible band for mixed CJK/English/code text — not exact BPE counts,
// just sane window-budget numbers.
func TestEstimateTextTokens_HeuristicBand(t *testing.T) {
	cases := []struct {
		text string
		min  int
		max  int
	}{
		{"hello world, this is a plain ASCII sentence used for testing.", 8, 30},
		{"这是一个用于测试 token 估算的中文句子，包含标点符号。", 10, 45},
		{"func estimateTextTokens(s string) int { return len(s) / 4 }", 10, 35},
	}
	for _, c := range cases {
		n := estimateTextTokens(c.text)
		if n < c.min || n > c.max {
			t.Fatalf("estimate %d out of [%d,%d] for %q", n, c.min, c.max, c.text)
		}
	}
	// Empty string is always zero.
	if estimateTextTokens("") != 0 {
		t.Fatal("empty string must estimate zero")
	}
}
