package agent

import "testing"

// useHeuristicEstimator disables the shared BPE codec for one test so legacy
// fixtures built on the character-heuristic scale keep asserting behavior
// (tier triggers, convergence) instead of estimator internals. Safe because
// package tests run sequentially without t.Parallel.
func useHeuristicEstimator(t *testing.T) {
	t.Helper()
	old := bpeCodec
	bpeCodec = nil
	t.Cleanup(func() { bpeCodec = old })
}

func TestBPETokenizer_CountsRealisticText(t *testing.T) {
	codec := bpeTokenizer()
	if codec == nil {
		t.Skip("bpe codec unavailable")
	}
	// Sanity: mixed CJK/English/code text should estimate within a plausible
	// band — not the character-heuristic's exact values, just sane.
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
