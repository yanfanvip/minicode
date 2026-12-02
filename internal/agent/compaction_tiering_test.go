package agent

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/provider"
)

// tierProfile returns a profile shaped like ResolveContextProfileWithOverride
// output for the given window, with LLM summarization disabled so tier 2/3
// take the deterministic truncation path.
func tierProfile(window int) *ModelContextProfile {
	p := &ModelContextProfile{
		ContextWindowTokens:  window,
		ReservedOutputTokens: 8192,
		ReservedToolTokens:   4096,
		UseLLMSummary:        false,
	}
	inputBudget := window - p.ReservedOutputTokens - p.ReservedToolTokens
	p.SoftLimitTokens = int(float64(inputBudget) * 0.75)
	p.HardLimitTokens = int(float64(inputBudget) * 0.90)
	p.RecentBudgetTokens = int(float64(inputBudget) * 0.35)
	if p.RecentBudgetTokens < 2048 {
		p.RecentBudgetTokens = 2048
	}
	p.ensureTierDefaults()
	return p
}

// textMessages builds n alternating user/assistant text messages of charsPerMsg
// ASCII characters each (~charsPerMsg/4 estimator tokens per message).
func textMessages(n, charsPerMsg int) []provider.ModelMessage {
	msgs := make([]provider.ModelMessage, 0, n)
	for i := 0; i < n; i++ {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		msgs = append(msgs, provider.ModelMessage{
			Role:    role,
			Content: mustJSON(strings.Repeat("x", charsPerMsg)),
		})
	}
	return msgs
}

// Tier 2 must converge to the soft target (≈RecentBudgetTokens), not to the
// tier-3 force target (~20% of the window) — over-compressing ordinary tier-2
// compaction discards history that still fits.
func TestTier2DoesNotConvergeToForceTarget(t *testing.T) {
	useHeuristicEstimator(t)
	lr := &LoopRunner{}
	profile := tierProfile(64_000)
	// ~35K estimator tokens lands in tier 2 (32K..44.8K for a 64K window).
	msgs := textMessages(20, 7_000)

	result := lr.PlanContext(PlanContextParams{Profile: profile, Messages: msgs})
	if result.Tier != 2 {
		t.Fatalf("expected tier 2, got %d (before=%d)", result.Tier, result.TokensBefore)
	}
	if !result.DidCompact {
		t.Fatal("tier 2 should compact")
	}
	if result.TokensAfter >= result.TokensBefore {
		t.Fatalf("tier 2 should reduce tokens: before=%d after=%d", result.TokensBefore, result.TokensAfter)
	}
	// Old bug: tier 2 fell through to the force target (12.8K here). The soft
	// path keeps roughly RecentBudgetTokens (~18K) of recent history.
	if result.TokensAfter < 14_000 {
		t.Fatalf("tier 2 over-compressed: after=%d, want >= 14000 (force target is %d)",
			result.TokensAfter, profile.ForceCompressTargetTokens)
	}
}

// With SummaryCooldown set, tier 2 must defer the summary path and fall back
// to tool-only pruning instead of summarizing at the threshold again.
func TestTier2SummaryCooldownDefersSummary(t *testing.T) {
	useHeuristicEstimator(t)
	lr := &LoopRunner{}
	profile := tierProfile(64_000)
	// All-text history: tool pruning shrinks nothing, so the ladder must
	// choose between the summary path and the cooldown deferral.
	msgs := textMessages(20, 7_000)

	cooldown := lr.PlanContext(PlanContextParams{
		Profile: profile, Messages: msgs, SummaryCooldown: true,
	})
	if cooldown.CacheReset {
		t.Fatal("cooldown must defer the summary path (no CacheReset)")
	}
	if cooldown.DidCompact {
		t.Fatal("cooldown deferral with nothing prunable must report no compaction")
	}
	if cooldown.TokensAfter != cooldown.TokensBefore {
		t.Fatal("cooldown deferral must not change tokens")
	}

	normal := lr.PlanContext(PlanContextParams{Profile: profile, Messages: msgs})
	if !normal.CacheReset || !normal.DidCompact {
		t.Fatalf("without cooldown tier 2 must run the summary path, got cacheReset=%v didCompact=%v",
			normal.CacheReset, normal.DidCompact)
	}
}

// Auto tier 3 must soft-land: when tool pruning alone reaches the force
// target, the LLM summary is skipped entirely.
func TestTier3SoftLandingSkipsSummary(t *testing.T) {
	useHeuristicEstimator(t)
	lr := &LoopRunner{}
	profile := tierProfile(32_000) // small-window ladder: force ~29.4K → target 16K
	msgs := []provider.ModelMessage{{Role: "user", Content: mustJSON("go")}}
	for i := 0; i < 10; i++ {
		id := fmt.Sprintf("call_%d", i)
		msgs = append(msgs,
			provider.ModelMessage{
				Role:      "assistant",
				ToolCalls: json.RawMessage(fmt.Sprintf(`[{"id":%q,"function":{"name":"read","arguments":"{}"}}]`, id)),
			},
			provider.ModelMessage{Role: "tool", ToolCallID: id, Name: "read", Content: mustJSON(strings.Repeat("x", 12_000))},
		)
	}

	result := lr.PlanContext(PlanContextParams{Profile: profile, Messages: msgs})
	if result.Tier != 3 {
		t.Fatalf("expected tier 3, got %d (before=%d)", result.Tier, result.TokensBefore)
	}
	if result.Reason != compactionReasonToolCompress {
		t.Fatalf("soft landing must attribute to tool compression, got %q", result.Reason)
	}
	if result.CacheReset {
		t.Fatal("soft landing must not take the summary path")
	}
	if result.TokensAfter > profile.ForceCompressTargetTokens {
		t.Fatalf("soft landing must land at/below the force target: after=%d target=%d",
			result.TokensAfter, profile.ForceCompressTargetTokens)
	}
	if !result.DidCompact {
		t.Fatal("soft landing should report compaction")
	}
}

// Manual Force keeps the full summary path even when pruning alone would
// suffice — the user asked for a cleanup.
func TestTier3ForceKeepsSummaryPath(t *testing.T) {
	lr := &LoopRunner{}
	profile := tierProfile(32_000)
	msgs := []provider.ModelMessage{{Role: "user", Content: mustJSON("go")}}
	for i := 0; i < 10; i++ {
		id := fmt.Sprintf("call_%d", i)
		msgs = append(msgs,
			provider.ModelMessage{
				Role:      "assistant",
				ToolCalls: json.RawMessage(fmt.Sprintf(`[{"id":%q,"function":{"name":"read","arguments":"{}"}}]`, id)),
			},
			provider.ModelMessage{Role: "tool", ToolCallID: id, Name: "read", Content: mustJSON(strings.Repeat("x", 12_000))},
		)
	}

	result := lr.PlanContext(PlanContextParams{Profile: profile, Messages: msgs, Force: true})
	if result.Tier != 3 {
		t.Fatalf("expected tier 3, got %d", result.Tier)
	}
	if result.Reason == compactionReasonToolCompress {
		t.Fatal("manual Force must not soft-land on tool compression alone")
	}
}

// The three most recent text messages keep a larger preview budget so
// decisions and paths from the latest exchanges survive summarization.
func TestRenderMessagesForSummary_RecentGetsLargerBudget(t *testing.T) {
	msgs := textMessages(5, 1_500) // over the 500-char budget, under the 2000-char recent budget
	out := renderMessagesForSummary(msgs)
	// Only the two older messages are cut at 500 chars; the three recent
	// ones fit the 2000-char budget.
	if got := strings.Count(out, "...(truncated)"); got != 2 {
		t.Fatalf("expected 2 truncated (older) messages, got %d markers:\n%s", got, out)
	}
}
