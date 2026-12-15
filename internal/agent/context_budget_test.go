package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/provider"
)

func TestInferContextWindow(t *testing.T) {
	if got := provider.HeuristicContextWindow("gpt-4o"); got != 128000 {
		t.Fatalf("gpt-4o heuristic window = %d, want 128000", got)
	}
	res := provider.ResolveContextWindow(provider.ResolveContextWindowInput{
		ModelID:      "gpt-4o",
		ProviderMeta: 128000,
	})
	if res.Tokens != 128000 || res.Source != provider.ContextWindowSourceProvider {
		t.Fatalf("explicit 128K must not be overwritten: %+v", res)
	}
}

func TestResolveContextProfileSoftLimit(t *testing.T) {
	p := ResolveContextProfile(nil, "gpt-4o", nil)
	if p.ContextWindowTokens != 128000 {
		t.Fatalf("context window = %d", p.ContextWindowTokens)
	}
	if p.SoftLimitTokens >= p.HardLimitTokens {
		t.Fatalf("soft %d must be < hard %d", p.SoftLimitTokens, p.HardLimitTokens)
	}
}

// 128K/256K band shrinks the verbatim recent budget so each compaction cycle
// (threshold → post-compaction size) is much longer and compactions are rarer.
func TestRecentBudgetRatioMidWindow(t *testing.T) {
	cases := []struct {
		window int
		ratio  float64
	}{
		{64_000, 0.35},
		{128_000, 0.28},
		{256_000, 0.28},
		{512_000, 0.35},
		{1_000_000, 0.35},
	}
	for _, tc := range cases {
		if got := recentBudgetRatioForWindow(tc.window); got != tc.ratio {
			t.Fatalf("window=%d ratio=%v want %v", tc.window, got, tc.ratio)
		}
		p := &ModelContextProfile{ContextWindowTokens: tc.window}
		p.ensureTierDefaults()
		// Threshold ladder must stay strictly increasing.
		if !(p.TierToolCompressTokens < p.TierSummaryTokens &&
			p.TierSummaryTokens < p.TierForceCompressTokens &&
			p.TierForceCompressTokens < tc.window) {
			t.Fatalf("window=%d ladder out of order: %d/%d/%d",
				tc.window, p.TierToolCompressTokens, p.TierSummaryTokens, p.TierForceCompressTokens)
		}
	}
}

func TestTierThresholdsScaleWithContextWindow(t *testing.T) {
	tests := []struct {
		name    string
		window  int
		tool    int
		summary int
		force   int
		target  int
	}{
		// 64K keeps default 30/50/70 → 20%
		{name: "64k", window: 64_000, tool: 19_200, summary: 32_000, force: 44_800, target: 12_800},
		// 128K / 256K elevated 50/70/85 → 20%
		{name: "128k", window: 128_000, tool: 64_000, summary: 89_600, force: 108_800, target: 25_600},
		{name: "256k", window: 256_000, tool: 128_000, summary: 179_200, force: 217_600, target: 51_200},
		// ≥512K default 30/50/70 → 20%
		{name: "512k", window: 512_000, tool: 153_600, summary: 256_000, force: 358_400, target: 102_400},
		{name: "1m", window: 1_000_000, tool: 300_000, summary: 500_000, force: 700_000, target: 200_000},
		{name: "2m", window: 2_000_000, tool: 600_000, summary: 1_000_000, force: 1_400_000, target: 400_000},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := &ModelContextProfile{ContextWindowTokens: tt.window}
			p.ensureTierDefaults()
			if p.TierToolCompressTokens != tt.tool ||
				p.TierSummaryTokens != tt.summary ||
				p.TierForceCompressTokens != tt.force ||
				p.ForceCompressTargetTokens != tt.target {
				t.Fatalf(
					"window=%d got %d/%d/%d→%d, want %d/%d/%d→%d",
					tt.window,
					p.TierToolCompressTokens,
					p.TierSummaryTokens,
					p.TierForceCompressTokens,
					p.ForceCompressTargetTokens,
					tt.tool,
					tt.summary,
					tt.force,
					tt.target,
				)
			}
		})
	}
}

func TestTierThresholdsSmallWindowLadder(t *testing.T) {
	p := &ModelContextProfile{ContextWindowTokens: 32_000}
	p.ensureTierDefaults()
	// Small windows keep proactive compaction enabled as a safety net:
	// 55% tool prune / 80% summary / 92% force → 50% target.
	for _, tt := range []struct {
		name string
		got  int
		want int
	}{
		{"tool", p.TierToolCompressTokens, 17_600},
		{"summary", p.TierSummaryTokens, 25_600},
		{"force", p.TierForceCompressTokens, 29_440},
		{"target", p.ForceCompressTargetTokens, 16_000},
	} {
		if diff := tt.got - tt.want; diff > 1 || diff < -1 {
			t.Fatalf("%s = %d, want ~%d", tt.name, tt.got, tt.want)
		}
	}
}

func TestAdjustCompactionStrategyDoesNotShiftTierThresholds(t *testing.T) {
	p := &ModelContextProfile{
		ContextWindowTokens: 1_000_000,
		SoftLimitTokens:     740_000,
		RecentBudgetTokens:  350_000,
	}
	p.ensureTierDefaults()
	strategy := adjustCompactionStrategy(p, strings.Repeat("system", 20_000), "summary", nil)
	if strategy.TierToolCompressTokens != 300_000 ||
		strategy.TierSummaryTokens != 500_000 ||
		strategy.TierForceCompressTokens != 700_000 {
		t.Fatalf("fixed overhead must not shift full-request thresholds: %+v", strategy)
	}
}

func TestMergeCompactionSummary(t *testing.T) {
	first := mergeCompactionSummary("", "first chunk")
	if !containsAll(first, summarySectionHeader, "first chunk") {
		t.Fatalf("unexpected first summary: %q", first)
	}
	merged := mergeCompactionSummary(first, "second chunk")
	if !containsAll(merged, "first chunk", "second chunk", "---") {
		t.Fatalf("unexpected merged summary: %q", merged)
	}
}

func TestSplitMessagesByTokenBudget(t *testing.T) {
	msgs := []provider.ModelMessage{
		{Role: "user", Content: mustJSON("short")},
		{Role: "assistant", Content: mustJSON(strings.Repeat("x", 4000))},
		{Role: "user", Content: mustJSON("tail")},
	}
	old, recent := splitMessagesByTokenBudget(msgs, 500)
	if len(old) == 0 || len(recent) == 0 {
		t.Fatalf("expected split old=%d recent=%d", len(old), len(recent))
	}
}

func containsAll(s string, parts ...string) bool {
	for _, p := range parts {
		if !strings.Contains(s, p) {
			return false
		}
	}
	return true
}

func mustJSON(s string) json.RawMessage {
	b, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	return b
}
