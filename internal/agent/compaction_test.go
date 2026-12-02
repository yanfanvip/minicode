package agent

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/provider"
)

// ============================================================================
// Test: splitMessagesByTokenBudget
// ============================================================================

func TestSplitMessagesByTokenBudget_NormalSplit(t *testing.T) {
	msgs := makeTestMessages(10, 200) // 10 messages, ~200 bytes each
	old, recent := splitMessagesByTokenBudget(msgs, 150)
	if len(old) == 0 {
		t.Fatal("expected old messages to be non-empty")
	}
	if len(recent) == 0 {
		t.Fatal("expected recent messages to be non-empty")
	}
	if len(old)+len(recent) != len(msgs) {
		t.Fatalf("split lost messages: old=%d recent=%d total=%d", len(old), len(recent), len(msgs))
	}
	t.Logf("split: old=%d, recent=%d", len(old), len(recent))
}

func TestSplitMessagesByTokenBudget_AllFitInBudget(t *testing.T) {
	msgs := makeTestMessages(3, 100)
	old, recent := splitMessagesByTokenBudget(msgs, 10000)
	if len(old) != 0 {
		t.Fatalf("expected no old messages, got %d", len(old))
	}
	if len(recent) != len(msgs) {
		t.Fatalf("expected all messages in recent, got %d", len(recent))
	}
}

func TestSplitMessagesByTokenBudget_NoneFitInBudget(t *testing.T) {
	msgs := makeTestMessages(5, 5000) // very large messages
	old, recent := splitMessagesByTokenBudget(msgs, 100)
	// When even one message exceeds budget, all go to "old"
	if len(old) == 0 {
		t.Fatal("expected old messages when budget is very small")
	}
	t.Logf("none-fit: old=%d, recent=%d", len(old), len(recent))
}

func TestSplitMessagesByTokenBudget_EmptyMessages(t *testing.T) {
	old, recent := splitMessagesByTokenBudget(nil, 1000)
	if old != nil || len(recent) != 0 {
		t.Fatalf("empty input should return nil old, empty recent: old=%v recent=%v", old, recent)
	}
}

func TestSplitMessagesByTokenBudget_ZeroBudget(t *testing.T) {
	msgs := makeTestMessages(5, 100)
	old, recent := splitMessagesByTokenBudget(msgs, 0)
	if old != nil || len(recent) != len(msgs) {
		t.Fatalf("zero budget should return nil old, all recent: old=%v recent=%d", old, len(recent))
	}
}

func TestSplitMessagesByTokenBudget_SingleMessage(t *testing.T) {
	useHeuristicEstimator(t)
	msgs := makeTestMessages(1, 500)
	old, recent := splitMessagesByTokenBudget(msgs, 100)
	// Single message exceeds budget → cut=1, old=msgs[:1], recent=nil
	if len(old) != 1 {
		t.Fatalf("expected 1 old message, got %d", len(old))
	}
	if recent != nil {
		t.Fatalf("expected nil recent, got %d", len(recent))
	}
}

// ============================================================================
// Test: ensureStartsWithUser
// ============================================================================

func TestEnsureStartsWithUser_AlreadyStartsWithUser(t *testing.T) {
	msgs := []provider.ModelMessage{
		{Role: "user", Content: mustJSON("hello")},
		{Role: "assistant", Content: mustJSON("hi")},
	}
	result := ensureStartsWithUser(msgs)
	if len(result) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(result))
	}
	if result[0].Role != "user" {
		t.Fatalf("expected first message to be user, got %s", result[0].Role)
	}
}

func TestEnsureStartsWithUser_SkipsNonUser(t *testing.T) {
	msgs := []provider.ModelMessage{
		{Role: "assistant", Content: mustJSON("thinking")},
		{Role: "tool", Content: mustJSON("result")},
		{Role: "user", Content: mustJSON("next question")},
		{Role: "assistant", Content: mustJSON("answer")},
	}
	result := ensureStartsWithUser(msgs)
	if len(result) != 2 {
		t.Fatalf("expected 2 messages after stripping, got %d", len(result))
	}
	if result[0].Role != "user" {
		t.Fatalf("expected first message to be user, got %s", result[0].Role)
	}
}

func TestEnsureStartsWithUser_NoUserMessages(t *testing.T) {
	msgs := []provider.ModelMessage{
		{Role: "assistant", Content: mustJSON("thinking")},
		{Role: "tool", Content: mustJSON("result")},
	}
	result := ensureStartsWithUser(msgs)
	if len(result) != 0 {
		t.Fatalf("expected empty result, got %d messages", len(result))
	}
}

func TestEnsureStartsWithUser_Empty(t *testing.T) {
	result := ensureStartsWithUser(nil)
	if len(result) != 0 {
		t.Fatalf("expected empty result, got %d", len(result))
	}
}

// TestSplitLeadingNonUser_HandsBackStrippedPrefix guards against the bug where
// ensureStartsWithUser's stripped prefix vanished silently: compactMessages
// must be able to recover exactly what was trimmed off recent's leading edge
// and fold it into oldMessages before summarizing, or that content is lost
// from both the summary and the sent request.
func TestSplitLeadingNonUser_HandsBackStrippedPrefix(t *testing.T) {
	msgs := []provider.ModelMessage{
		{Role: "tool", Content: mustJSON("file contents")},
		{Role: "assistant", Content: mustJSON("here is what I found")},
		{Role: "user", Content: mustJSON("now refactor it")},
		{Role: "assistant", Content: mustJSON("done")},
	}
	stripped, remaining := splitLeadingNonUser(msgs)
	if len(stripped) != 2 {
		t.Fatalf("expected 2 stripped messages, got %d", len(stripped))
	}
	if stripped[0].Role != "tool" || stripped[1].Role != "assistant" {
		t.Fatalf("unexpected stripped roles: %v", []string{stripped[0].Role, stripped[1].Role})
	}
	if len(remaining) != 2 || remaining[0].Role != "user" {
		t.Fatalf("expected remaining to start at the user message, got %+v", remaining)
	}
	// Reassembling stripped+remaining must reproduce the original set —
	// nothing may be dropped by splitLeadingNonUser itself.
	if len(stripped)+len(remaining) != len(msgs) {
		t.Fatalf("stripped+remaining lost messages: %d+%d != %d", len(stripped), len(remaining), len(msgs))
	}
}

func TestSplitLeadingNonUser_NoStrip(t *testing.T) {
	msgs := []provider.ModelMessage{
		{Role: "user", Content: mustJSON("hi")},
	}
	stripped, remaining := splitLeadingNonUser(msgs)
	if len(stripped) != 0 {
		t.Fatalf("expected nothing stripped, got %d", len(stripped))
	}
	if len(remaining) != 1 {
		t.Fatalf("expected 1 remaining message, got %d", len(remaining))
	}
}

// ============================================================================
// Test: compactMessagesTruncate
// ============================================================================

func TestCompactMessagesTruncate_ReducesMessages(t *testing.T) {
	msgs := makeTestMessages(20, 300)
	strategy := CompactionStrategy{RecentBudgetTokens: 500}
	result := compactMessagesTruncate(msgs, strategy, true)

	if len(result) >= len(msgs) {
		t.Fatalf("compaction should reduce messages: before=%d after=%d", len(msgs), len(result))
	}

	// First message should have the compression annotation
	var content string
	if result[0].Content != nil {
		_ = json.Unmarshal(result[0].Content, &content)
	}
	if !strings.Contains(content, "上下文已自动压缩") {
		t.Fatalf("first message should contain compression annotation, got: %q", content[:min(100, len(content))])
	}
	t.Logf("truncated from %d to %d messages", len(msgs), len(result))
}

func TestCompactMessagesTruncate_TwoMessages(t *testing.T) {
	msgs := makeTestMessages(2, 100)
	strategy := CompactionStrategy{RecentBudgetTokens: 500}
	result := compactMessagesTruncate(msgs, strategy, true)
	// <=2 messages should not be truncated
	if len(result) != 2 {
		t.Fatalf("2 messages should not be truncated, got %d", len(result))
	}
}

func TestCompactMessagesTruncate_DoesNotMutateOriginalContent(t *testing.T) {
	// Create messages where we can detect mutation
	originalContent := "original user message that should not be mutated"
	msgs := []provider.ModelMessage{
		{Role: "user", Content: mustJSON(originalContent)},
		{Role: "assistant", Content: mustJSON(strings.Repeat("x", 3000))},
		{Role: "user", Content: mustJSON("second question")},
		{Role: "assistant", Content: mustJSON(strings.Repeat("y", 3000))},
		{Role: "user", Content: mustJSON("third question")},
	}
	strategy := CompactionStrategy{RecentBudgetTokens: 1000}
	result := compactMessagesTruncate(msgs, strategy, true)

	// Check: the ORIGINAL first user message content should not be modified
	var firstContent string
	if msgs[0].Content != nil {
		_ = json.Unmarshal(msgs[0].Content, &firstContent)
	}
	if firstContent != originalContent {
		t.Fatalf("BUG: original message content was mutated! got: %q", firstContent)
	}

	// Check: result should have annotation
	var resultContent string
	if result[0].Content != nil {
		_ = json.Unmarshal(result[0].Content, &resultContent)
	}
	if !strings.Contains(resultContent, "上下文已自动压缩") {
		t.Fatalf("result should have annotation, got: %q", resultContent[:min(80, len(resultContent))])
	}
}

func TestCompactMessagesTruncate_FallbackToHalfWhenAllExceedBudget(t *testing.T) {
	// Create messages where each exceeds the budget individually
	msgs := []provider.ModelMessage{
		{Role: "user", Content: mustJSON(strings.Repeat("a", 10000))},
		{Role: "assistant", Content: mustJSON(strings.Repeat("b", 10000))},
		{Role: "user", Content: mustJSON(strings.Repeat("c", 10000))},
		{Role: "assistant", Content: mustJSON(strings.Repeat("d", 10000))},
		{Role: "user", Content: mustJSON(strings.Repeat("e", 10000))},
	}
	strategy := CompactionStrategy{RecentBudgetTokens: 100}
	result := compactMessagesTruncate(msgs, strategy, true)
	// Should fall back to half-split
	if len(result) >= len(msgs) {
		t.Fatalf("should truncate even when all exceed budget: before=%d after=%d", len(msgs), len(result))
	}
}

// ============================================================================
// Test: estimateTextTokens
// ============================================================================

func TestEstimateTextTokens_English(t *testing.T) {
	text := "hello world, this is a test message"
	tokens := estimateTextTokens(text)
	runeCount := len([]rune(text))
	if tokens < runeCount/5 || tokens > runeCount/2 {
		t.Fatalf("english estimate out of expected range: tokens=%d runes=%d", tokens, runeCount)
	}
	t.Logf("english: %d chars → %d tokens", runeCount, tokens)
}

func TestEstimateTextTokens_Chinese(t *testing.T) {
	text := "你好世界，这是一条测试消息"
	tokens := estimateTextTokens(text)
	runeCount := len([]rune(text))
	t.Logf("chinese: %d chars → %d tokens (ratio=%.2f)", runeCount, tokens, float64(tokens)/float64(runeCount))
	if tokens < runeCount {
		t.Errorf("chinese token estimate is too low: %d tokens for %d chars", tokens, runeCount)
	}
}

func TestEstimateTextTokens_Empty(t *testing.T) {
	if estimateTextTokens("") != 0 {
		t.Fatal("empty string should return 0 tokens")
	}
}

func TestEstimateTextTokens_JSONContent(t *testing.T) {
	// Simulate what happens with Content field (json.RawMessage)
	content, _ := json.Marshal("hello world")
	tokens := estimateTextTokens(string(content))
	t.Logf("JSON content %q → %d tokens", string(content), tokens)
	// Content includes JSON quotes: "\"hello world\"" = 14 runes
	// Actual text "hello world" = 11 runes
	// Token estimate inflates by ~27% due to JSON wrapper
}

// ============================================================================
// Test: PlanContext
// ============================================================================

func TestPlanContext_NoCompactionBelowSoftLimit(t *testing.T) {
	lr := &LoopRunner{}
	profile := &ModelContextProfile{
		ContextWindowTokens: 128000,
		SoftLimitTokens:     80000,
		HardLimitTokens:     100000,
		RecentBudgetTokens:  40000,
		UseLLMSummary:       false,
	}

	msgs := makeTestMessages(3, 100)
	result := lr.PlanContext(PlanContextParams{
		Profile:  profile,
		Messages: msgs,
		Tools:    makeTestTools(),
	})

	if result.DidCompact {
		t.Fatal("should not compact when below soft limit")
	}
	if result.TokensAfter != result.TokensBefore {
		t.Fatal("tokens should not change when no compaction")
	}
}

func TestPlanContext_TierZeroDoesNotMutateToolResults(t *testing.T) {
	lr := &LoopRunner{}
	profile := &ModelContextProfile{
		ContextWindowTokens: 64_000,
		SoftLimitTokens:     38_000,
		HardLimitTokens:     46_000,
		RecentBudgetTokens:  18_000,
		UseLLMSummary:       false,
	}
	msgs := []provider.ModelMessage{
		{Role: "user", Content: mustJSON("read it")},
		{Role: "assistant", ToolCalls: json.RawMessage(`[{"id":"c1","function":{"name":"read","arguments":"{}"}}]`)},
		{Role: "tool", ToolCallID: "c1", Name: "read", Content: mustJSON(strings.Repeat("x", 17_000))},
	}
	original := append([]provider.ModelMessage(nil), msgs...)
	result := lr.PlanContext(PlanContextParams{Profile: profile, Messages: msgs})
	if result.DidCompact {
		t.Fatal("tier zero must not report compaction")
	}
	if !reflect.DeepEqual(result.Messages, original) {
		t.Fatal("tier zero must not pre-compress tool results")
	}
}

func TestPruneStaleToolExchangesRemovesCompletePairs(t *testing.T) {
	msgs := []provider.ModelMessage{{Role: "user", Content: mustJSON("start")}}
	for i := 0; i < 5; i++ {
		id := fmt.Sprintf("call_%d", i)
		msgs = append(msgs,
			provider.ModelMessage{
				Role:      "assistant",
				ToolCalls: json.RawMessage(fmt.Sprintf(`[{"id":%q,"function":{"name":"read","arguments":"{}"}}]`, id)),
			},
			provider.ModelMessage{Role: "tool", ToolCallID: id, Name: "read", Content: mustJSON("output")},
		)
	}
	got := pruneStaleToolExchanges(msgs, 2)
	if len(got) != 5 {
		t.Fatalf("expected user plus two complete exchanges, got %d messages", len(got))
	}
	assertToolMessagesPaired(t, got)
}

func TestPruneStaleToolExchangesPreservesUnsafeChains(t *testing.T) {
	tests := []struct {
		name string
		msgs []provider.ModelMessage
	}{
		{
			name: "incomplete",
			msgs: []provider.ModelMessage{
				{Role: "assistant", ToolCalls: json.RawMessage(`[{"id":"c1","function":{"name":"read"}}]`)},
			},
		},
		{
			name: "write",
			msgs: []provider.ModelMessage{
				{Role: "assistant", ToolCalls: json.RawMessage(`[{"id":"c1","function":{"name":"edit"}}]`)},
				{Role: "tool", ToolCallID: "c1", Name: "edit", Content: mustJSON("ok")},
			},
		},
		{
			name: "image",
			msgs: []provider.ModelMessage{
				{Role: "assistant", ToolCalls: json.RawMessage(`[{"id":"c1","function":{"name":"read"}}]`)},
				{
					Role: "tool", ToolCallID: "c1", Name: "read", Content: mustJSON("image"),
					Images: []provider.MessageImage{{Data: "abc"}},
				},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := pruneStaleToolExchanges(tt.msgs, 0)
			if !reflect.DeepEqual(got, tt.msgs) {
				t.Fatalf("unsafe tool chain must be preserved: got %#v", got)
			}
		})
	}
}

func TestPlanContext_TierOnePreservesMessageStructure(t *testing.T) {
	useHeuristicEstimator(t)
	lr := &LoopRunner{}
	profile := &ModelContextProfile{
		ContextWindowTokens:       64_000,
		SoftLimitTokens:           38_000,
		HardLimitTokens:           46_000,
		RecentBudgetTokens:        18_000,
		UseLLMSummary:             false,
		ToolKeepExchanges:         8, // keep all exchanges in this fixture
		PruneProtectToolTokens:    1_000,
		PruneMinimumReclaimTokens: 500,
		ProtectRecentUserTurns:    2,
		ToolMaxUncompressedBytes:  256,
		ToolResultTokenBudget:     2_000,
		ToolReadKeepWindow:        2,
	}
	msgs := []provider.ModelMessage{
		{Role: "user", Content: mustJSON("u1")},
	}
	for i := 0; i < 6; i++ {
		id := fmt.Sprintf("call_%d", i)
		msgs = append(msgs,
			provider.ModelMessage{
				Role:      "assistant",
				ToolCalls: json.RawMessage(fmt.Sprintf(`[{"id":%q,"function":{"name":"read","arguments":"{\"path\":\"f%d.go\"}"}}]`, id, i)),
			},
			provider.ModelMessage{
				Role: "tool", ToolCallID: id, Name: "read",
				Content: mustJSON(strings.Repeat("result ", 2_000)),
			},
			provider.ModelMessage{Role: "user", Content: mustJSON(fmt.Sprintf("follow_%d", i))},
		)
	}
	beforeIDs := SerializeToolCallIDs(msgs)
	result := lr.PlanContext(PlanContextParams{Profile: profile, Messages: msgs})
	if !result.DidCompact {
		t.Fatalf("expected tier-one small compaction, tokens=%d", result.TokensBefore)
	}
	if result.Reason != compactionReasonToolCompress && result.Reason != compactionReasonToolPrune {
		t.Fatalf("unexpected reason %q", result.Reason)
	}
	if result.CacheReset {
		t.Fatal("small compaction must not reset KV cache epoch")
	}
	if result.TokensAfter >= result.TokensBefore {
		t.Fatalf("small compaction must reduce tokens: %d -> %d", result.TokensBefore, result.TokensAfter)
	}
	// With keep window covering all exchanges, IDs stay stable under result-only compression.
	if result.Reason == compactionReasonToolCompress && SerializeToolCallIDs(result.Messages) != beforeIDs {
		t.Fatalf("tool call/result IDs must stay stable when exchanges are kept")
	}
	assertToolMessagesPaired(t, result.Messages)
}

func TestApplySmallCompaction_KeepsRecentArgsDropsOldExchanges(t *testing.T) {
	profile := &ModelContextProfile{ContextWindowTokens: 64_000}
	profile.ensureTierDefaults()
	profile.ToolKeepExchanges = 2
	profile.PruneMinimumReclaimTokens = 1
	profile.PruneProtectToolTokens = 1
	strategy := profile.Strategy()

	msgs := []provider.ModelMessage{{Role: "user", Content: mustJSON("start")}}
	for i := 0; i < 5; i++ {
		id := fmt.Sprintf("r%d", i)
		args := fmt.Sprintf(`{"path":"file%d.go","content":%q}`, i, strings.Repeat("x", 500))
		// read-only exchange (no content key needed for read, but path is enough)
		args = fmt.Sprintf(`{"path":"file%d.go"}`, i)
		msgs = append(msgs,
			provider.ModelMessage{
				Role:      "assistant",
				ToolCalls: json.RawMessage(fmt.Sprintf(`[{"id":%q,"type":"function","function":{"name":"read","arguments":%q}}]`, id, args)),
			},
			provider.ModelMessage{
				Role: "tool", ToolCallID: id, Name: "read",
				Content: mustJSON(strings.Repeat("body ", 800)),
			},
		)
	}
	out := applySmallCompaction(msgs, strategy, profile)
	assertToolMessagesPaired(t, out)
	if len(out) >= len(msgs) {
		t.Fatalf("expected old read exchanges removed: before=%d after=%d", len(msgs), len(out))
	}
	// Remaining assistant tool_calls should be the newest ones with path args intact.
	var keptPaths int
	for _, m := range out {
		if m.Role != "assistant" || len(m.ToolCalls) == 0 {
			continue
		}
		var calls []struct {
			Function struct {
				Arguments string `json:"arguments"`
			} `json:"function"`
		}
		if err := json.Unmarshal(m.ToolCalls, &calls); err != nil || len(calls) == 0 {
			t.Fatalf("parse kept tool calls: %v %s", err, m.ToolCalls)
		}
		var args map[string]any
		if err := json.Unmarshal([]byte(calls[0].Function.Arguments), &args); err != nil {
			t.Fatalf("parse kept args: %v %s", err, calls[0].Function.Arguments)
		}
		if _, ok := args["path"]; !ok {
			t.Fatalf("kept tool call should retain path arg: %s", calls[0].Function.Arguments)
		}
		keptPaths++
	}
	if keptPaths > profile.ToolKeepExchanges {
		t.Fatalf("kept %d exchanges, want <= %d", keptPaths, profile.ToolKeepExchanges)
	}
}

func TestCollapseStaleToolCallArguments_WriteBodyOmitted(t *testing.T) {
	big := strings.Repeat("line\n", 200)
	args := fmt.Sprintf(`{"path":"a.go","content":%q}`, big)
	msgs := []provider.ModelMessage{
		{Role: "user", Content: mustJSON("u")},
		{
			Role:      "assistant",
			ToolCalls: json.RawMessage(fmt.Sprintf(`[{"id":"w1","type":"function","function":{"name":"write","arguments":%q}}]`, args)),
		},
		{Role: "tool", ToolCallID: "w1", Name: "write", Content: mustJSON("written")},
		{Role: "user", Content: mustJSON("u2")},
		{
			Role:      "assistant",
			ToolCalls: json.RawMessage(`[{"id":"w2","type":"function","function":{"name":"write","arguments":"{\"path\":\"b.go\",\"content\":\"short\"}"}}]`),
		},
		{Role: "tool", ToolCallID: "w2", Name: "write", Content: mustJSON("written")},
	}
	out := collapseStaleToolCallArguments(msgs, 1)
	var firstArgs string
	var calls []struct {
		Function struct {
			Arguments string `json:"arguments"`
		} `json:"function"`
	}
	if err := json.Unmarshal(out[1].ToolCalls, &calls); err != nil || len(calls) != 1 {
		t.Fatalf("parse collapsed calls: %v %s", err, out[1].ToolCalls)
	}
	firstArgs = calls[0].Function.Arguments
	if !strings.Contains(firstArgs, "omitted") || !strings.Contains(firstArgs, "a.go") {
		t.Fatalf("old write args should omit body but keep path, got %s", firstArgs)
	}
	if strings.Contains(firstArgs, "line\n") {
		t.Fatal("old write body must not remain in arguments")
	}
	// Newest kept fully.
	if err := json.Unmarshal(out[4].ToolCalls, &calls); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(calls[0].Function.Arguments, "short") {
		t.Fatalf("recent write args must stay detailed, got %s", calls[0].Function.Arguments)
	}
	_ = firstArgs
}

func TestPlanContext_TierThreeConvergesToScaledTarget(t *testing.T) {
	useHeuristicEstimator(t)
	lr := &LoopRunner{}
	profile := &ModelContextProfile{
		ContextWindowTokens: 64_000,
		SoftLimitTokens:     38_000,
		HardLimitTokens:     46_000,
		RecentBudgetTokens:  18_000,
		UseLLMSummary:       false,
	}
	msgs := makeTestMessages(100, 2_000)
	result := lr.PlanContext(PlanContextParams{Profile: profile, Messages: msgs})
	target := int(float64(profile.ContextWindowTokens) * ForceCompressTargetRatio)
	if !result.DidCompact {
		t.Fatalf("tier three should compact payload with %d tokens", result.TokensBefore)
	}
	if result.TokensAfter > target {
		t.Fatalf("tier three did not converge to target: after=%d target=%d", result.TokensAfter, target)
	}
	if len(result.Messages) >= len(msgs) {
		t.Fatalf("tier three must reduce messages: %d -> %d", len(msgs), len(result.Messages))
	}
}

func TestPlanContext_TierThreeReportsUnreachableFixedOverhead(t *testing.T) {
	useHeuristicEstimator(t)
	lr := &LoopRunner{}
	profile := &ModelContextProfile{
		ContextWindowTokens: 64_000,
		SoftLimitTokens:     38_000,
		HardLimitTokens:     46_000,
		RecentBudgetTokens:  18_000,
		UseLLMSummary:       false,
	}
	result := lr.PlanContext(PlanContextParams{
		Profile:    profile,
		BaseSystem: strings.Repeat("system ", 10_000),
		Messages:   makeTestMessages(80, 1_500),
	})
	if !result.DidCompact {
		t.Fatalf("expected compaction with oversized fixed overhead, before=%d", result.TokensBefore)
	}
	if result.Reason != compactionReasonTargetUnreachable {
		t.Fatalf("expected unreachable target reason, got %q", result.Reason)
	}
}

func TestPlanContext_TriggersCompactionAboveSoftLimit(t *testing.T) {
	useHeuristicEstimator(t)
	lr := &LoopRunner{}
	profile := &ModelContextProfile{
		ContextWindowTokens: 128000,
		SoftLimitTokens:     1000, // very low to trigger compaction
		HardLimitTokens:     2000,
		RecentBudgetTokens:  500,
		UseLLMSummary:       false,
		// Set tier thresholds to trigger compaction for this test payload
		TierToolCompressTokens:  1000,
		TierSummaryTokens:       1500,
		TierForceCompressTokens: 8000,
	}

	msgs := makeTestMessages(20, 500) // 20 messages * ~500 bytes = way over soft limit
	result := lr.PlanContext(PlanContextParams{
		Profile:  profile,
		Messages: msgs,
		Tools:    makeTestTools(),
	})

	if !result.DidCompact {
		t.Fatalf("should compact when above soft limit (tokens=%d, soft=%d)", result.TokensBefore, profile.SoftLimitTokens)
	}
	if len(result.Messages) >= len(msgs) {
		t.Fatalf("compaction should reduce messages: before=%d after=%d (reason=%s)", len(msgs), len(result.Messages), result.Reason)
	}
	t.Logf("compaction: %d → %d messages, %d → %d tokens (%.1f%% reduction)",
		len(msgs), len(result.Messages),
		result.TokensBefore, result.TokensAfter,
		float64(result.TokensBefore-result.TokensAfter)/float64(result.TokensBefore)*100)
}

func TestPlanContext_HardLimitFallback(t *testing.T) {
	useHeuristicEstimator(t)
	lr := &LoopRunner{}
	profile := &ModelContextProfile{
		ContextWindowTokens: 128000,
		SoftLimitTokens:     100,
		HardLimitTokens:     200,
		RecentBudgetTokens:  50,
		UseLLMSummary:       false,
		// Set tier thresholds to trigger force compression for this test payload
		TierToolCompressTokens:  1000,
		TierSummaryTokens:       5000,
		TierForceCompressTokens: 10000,
	}

	// Create messages where compaction won't help much (all very large)
	msgs := makeTestMessages(5, 5000)
	result := lr.PlanContext(PlanContextParams{
		Profile:  profile,
		Messages: msgs,
		Tools:    makeTestTools(),
	})

	if !result.DidCompact {
		t.Fatal("should compact when above hard limit")
	}
	t.Logf("hard-limit: %d → %d messages, tokens: %d → %d",
		len(msgs), len(result.Messages), result.TokensBefore, result.TokensAfter)
}

func TestPlanContext_TwoMessagesNoCompaction(t *testing.T) {
	lr := &LoopRunner{}
	profile := &ModelContextProfile{
		ContextWindowTokens: 128000,
		SoftLimitTokens:     1000,
		HardLimitTokens:     50000, // above soft but below hard
		RecentBudgetTokens:  500,
		UseLLMSummary:       false,
	}

	msgs := makeTestMessages(2, 2000)
	result := lr.PlanContext(PlanContextParams{
		Profile:  profile,
		Messages: msgs,
		Tools:    makeTestTools(),
	})

	// Should NOT compact: tokens < hardLimit && len(msgs) <= 2
	if result.DidCompact {
		t.Fatal("should not compact with <=2 messages below hard limit")
	}
}

func TestPlanContext_NilProfile(t *testing.T) {
	lr := &LoopRunner{}
	msgs := makeTestMessages(10, 500)
	result := lr.PlanContext(PlanContextParams{
		Profile:  nil,
		Messages: msgs,
	})

	if result.DidCompact {
		t.Fatal("should not compact with nil profile")
	}
	if len(result.Messages) != len(msgs) {
		t.Fatal("messages should be unchanged with nil profile")
	}
}

func TestPlanContext_SessionSummaryNotLostOnNoCompaction(t *testing.T) {
	lr := &LoopRunner{}
	profile := &ModelContextProfile{
		ContextWindowTokens: 128000,
		SoftLimitTokens:     100000,
		HardLimitTokens:     110000,
		RecentBudgetTokens:  40000,
	}

	existingSummary := "重要的历史上下文：之前修改了 main.go 文件..."
	msgs := makeTestMessages(3, 100)
	result := lr.PlanContext(PlanContextParams{
		Profile:        profile,
		Messages:       msgs,
		SessionSummary: existingSummary,
	})

	if result.SessionSummary != existingSummary {
		t.Fatalf("session summary should be preserved when no compaction: got %q", result.SessionSummary)
	}
}

// ============================================================================
// Test: Compression effectiveness
// ============================================================================

func TestCompaction_ReducesTokenCount(t *testing.T) {
	lr := &LoopRunner{}
	profile := &ModelContextProfile{
		ContextWindowTokens: 128000,
		SoftLimitTokens:     3000, // lower to trigger compaction
		HardLimitTokens:     5000,
		RecentBudgetTokens:  1500,
		UseLLMSummary:       false,
		// Set tier thresholds to trigger compaction for this test payload
		TierToolCompressTokens:  500,
		TierSummaryTokens:       10000,
		TierForceCompressTokens: 20000,
	}

	// Simulate a long conversation with tool results
	var msgs []provider.ModelMessage
	for i := 0; i < 30; i++ {
		if i%3 == 0 {
			msgs = append(msgs, provider.ModelMessage{Role: "user", Content: mustJSON(fmt.Sprintf("question %d: %s", i, strings.Repeat("text ", 50)))})
		} else if i%3 == 1 {
			msgs = append(msgs, provider.ModelMessage{
				Role:      "assistant",
				ToolCalls: json.RawMessage(fmt.Sprintf(`[{"id":"call_%d","type":"function","function":{"name":"read","arguments":"{}"}}]`, i)),
			})
		} else {
			msgs = append(msgs, provider.ModelMessage{
				Role:       "tool",
				Content:    mustJSON(strings.Repeat("code line content here\n", 80)),
				ToolCallID: fmt.Sprintf("call_%d", i-1),
				Name:       "read",
			})
		}
	}

	result := lr.PlanContext(PlanContextParams{
		Profile:  profile,
		Messages: msgs,
		Tools:    makeTestTools(),
	})

	if !result.DidCompact {
		t.Fatal("should compact long conversation")
	}
	if result.TokensAfter >= result.TokensBefore {
		t.Fatalf("compaction should reduce tokens: before=%d after=%d", result.TokensBefore, result.TokensAfter)
	}
	reduction := float64(result.TokensBefore-result.TokensAfter) / float64(result.TokensBefore) * 100
	t.Logf("conversation compaction: %d msgs → %d msgs, %d → %d tokens (%.1f%% reduction)",
		len(msgs), len(result.Messages), result.TokensBefore, result.TokensAfter, reduction)
	if reduction < 20 {
		t.Errorf("compaction reduction too low: %.1f%% (expected >20%%)", reduction)
	}
}

// ============================================================================
// Test: Memory mode compaction behavior
// ============================================================================

func TestCompaction_MemoryModeSmallMessageNoTrigger(t *testing.T) {
	// Simulate memory mode: only last user message + tool interactions
	lr := &LoopRunner{}
	profile := &ModelContextProfile{
		ContextWindowTokens: 128000,
		SoftLimitTokens:     80000,
		HardLimitTokens:     100000,
		RecentBudgetTokens:  40000,
	}

	// Memory mode: user message stays stable; memory context is in L1 SessionSummary.
	msgs := []provider.ModelMessage{
		{Role: "user", Content: mustJSON("help me fix the bug")},
		{Role: "assistant", Content: mustJSON("let me look at the code")},
		{Role: "assistant", ToolCalls: mustJSON(`[{"id":"call_1","type":"function","function":{"name":"read","arguments":"{}"}}]`)},
		{Role: "tool", Content: mustJSON("func main() { ... }"), ToolCallID: "call_1", Name: "read"},
	}

	result := lr.PlanContext(PlanContextParams{
		Profile:    profile,
		Messages:   msgs,
		BaseSystem: strings.Repeat("system prompt ", 500),
		Tools:      makeTestTools(),
	})

	if result.DidCompact {
		t.Log("memory mode triggered compaction (system prompt large enough)")
	} else {
		t.Log("memory mode: no compaction needed (messages are small)")
	}
	t.Logf("memory mode tokens: %d (soft=%d, hard=%d)", result.TokensBefore, profile.SoftLimitTokens, profile.HardLimitTokens)
}

// ============================================================================
// Test: mergeCompactionSummary
// ============================================================================

func TestMergeCompactionSummary_EmptyExisting(t *testing.T) {
	result := mergeCompactionSummary("", "new summary")
	if !strings.Contains(result, summarySectionHeader) {
		t.Fatal("should add section header for new summary")
	}
	if !strings.Contains(result, "new summary") {
		t.Fatal("should contain the new summary")
	}
}

func TestMergeCompactionSummary_EmptyDelta(t *testing.T) {
	existing := "existing summary"
	result := mergeCompactionSummary(existing, "")
	if result != existing {
		t.Fatalf("empty delta should return existing: got %q", result)
	}
}

func TestMergeCompactionSummary_Merge(t *testing.T) {
	first := mergeCompactionSummary("", "first")
	second := mergeCompactionSummary(first, "second")
	if !strings.Contains(second, "first") || !strings.Contains(second, "second") {
		t.Fatal("merged summary should contain both parts")
	}
	if !strings.Contains(second, "---") {
		t.Fatal("merged summary should have separator")
	}
}

// ============================================================================
// Test: renderMessagesForSummary
// ============================================================================

func TestRenderMessagesForSummary(t *testing.T) {
	msgs := []provider.ModelMessage{
		{Role: "user", Content: mustJSON("what is the bug?")},
		{Role: "assistant", Content: mustJSON("let me check")},
		{Role: "assistant", ToolCalls: mustJSON(`[{"id":"c1"}]`)},
		{Role: "tool", Content: mustJSON("func main() { return }"), Name: "read"},
	}
	rendered := renderMessagesForSummary(msgs)
	if rendered == "" {
		t.Fatal("rendered summary should not be empty")
	}
	if !strings.Contains(rendered, "what is the bug?") {
		t.Fatal("should contain user message")
	}
	if !strings.Contains(rendered, "[tool result read]") {
		t.Fatal("should contain tool result")
	}
}

func TestRenderMessagesForSummary_TruncatesLongToolResults(t *testing.T) {
	longOutput := strings.Repeat("line of code\n", 100)
	msgs := []provider.ModelMessage{
		{Role: "tool", Content: mustJSON(longOutput), Name: "read"},
	}
	rendered := renderMessagesForSummary(msgs)
	if strings.Contains(rendered, longOutput) {
		t.Fatal("long tool results should not appear in full")
	}
	if !strings.Contains(rendered, "[tool result read]: ok") {
		t.Fatal("should use compact ok format")
	}
	if !strings.Contains(rendered, "bytes)") {
		t.Fatal("should include byte count")
	}
}

func TestRenderMessagesForSummary_CompactToolCalls(t *testing.T) {
	toolCalls := json.RawMessage(`[{"id":"c1","function":{"name":"read","arguments":"{\"path\":\"main.go\"}"}}]`)
	msgs := []provider.ModelMessage{
		{Role: "assistant", ToolCalls: toolCalls},
	}
	rendered := renderMessagesForSummary(msgs)
	if strings.Contains(rendered, `"function"`) {
		t.Fatal("should not include raw tool call JSON")
	}
	if !strings.Contains(rendered, "[tool call read] path=main.go") {
		t.Fatalf("unexpected compact tool call format: %q", rendered)
	}
}

// ============================================================================
// Test: capCompactionSummaryText
// ============================================================================

func TestCapCompactionSummaryText_ShortText(t *testing.T) {
	text := "short summary"
	result := capCompactionSummaryText(text)
	if result != text {
		t.Fatalf("short text should be unchanged: got %q", result)
	}
}

func TestCapCompactionSummaryText_LongText(t *testing.T) {
	text := strings.Repeat("x", MaxSessionSummaryChars+1000)
	result := capCompactionSummaryText(text)
	if len(result) > MaxSessionSummaryChars+100 {
		t.Fatalf("long text should be capped: got %d chars (max=%d)", len(result), MaxSessionSummaryChars)
	}
}

// ============================================================================
// Test: PlanContext with Force flag
// ============================================================================

func TestPlanContext_ForceCompaction(t *testing.T) {
	lr := &LoopRunner{}
	profile := &ModelContextProfile{
		ContextWindowTokens: 128000,
		SoftLimitTokens:     100000,
		HardLimitTokens:     110000,
		RecentBudgetTokens:  500, // small budget so split actually separates messages
		UseLLMSummary:       false,
	}

	msgs := makeTestMessages(20, 200) // 20 messages, enough to exceed 500 token budget
	result := lr.PlanContext(PlanContextParams{
		Profile:  profile,
		Messages: msgs,
		Force:    true,
		Tools:    makeTestTools(),
	})

	if !result.DidCompact {
		t.Fatal("Force=true should trigger compaction even below soft limit")
	}
	if len(result.Messages) >= len(msgs) {
		t.Fatalf("Force compaction should reduce messages: before=%d after=%d", len(msgs), len(result.Messages))
	}
	t.Logf("force compaction: %d → %d messages", len(msgs), len(result.Messages))
}

// ============================================================================
// Test: shouldSkipTurnSummary
// ============================================================================

func TestShouldSkipTurnSummary_SmallTurn(t *testing.T) {
	msgs := []provider.ModelMessage{
		{Role: "user", Content: mustJSON("hi")},
		{Role: "assistant", Content: mustJSON("hello")},
	}
	if !shouldSkipTurnSummary(msgs) {
		t.Fatal("small turn should be skipped")
	}
}

func TestShouldSkipTurnSummary_LargeTurn(t *testing.T) {
	useHeuristicEstimator(t)
	msgs := makeTestMessages(10, 700)
	if shouldSkipTurnSummary(msgs) {
		t.Fatal("large turn should NOT be skipped")
	}
}

// ============================================================================
// Helpers
// ============================================================================

func makeTestMessages(count int, sizeBytes int) []provider.ModelMessage {
	msgs := make([]provider.ModelMessage, count)
	content := strings.Repeat("x", sizeBytes)
	for i := 0; i < count; i++ {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		msgs[i] = provider.ModelMessage{
			Role:    role,
			Content: mustJSON(fmt.Sprintf("msg%d: %s", i, content)),
		}
	}
	return msgs
}

func makeTestTools() []provider.ToolDefinition {
	return []provider.ToolDefinition{
		{Name: "read", Description: "读取文件", Parameters: json.RawMessage(`{"type":"object"}`)},
		{Name: "bash", Description: "运行命令", Parameters: json.RawMessage(`{"type":"object"}`)},
	}
}

func assertToolMessagesPaired(t *testing.T, messages []provider.ModelMessage) {
	t.Helper()
	pending := make(map[string]bool)
	for _, m := range messages {
		if m.Role == "assistant" && len(m.ToolCalls) > 0 {
			var calls []struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(m.ToolCalls, &calls); err != nil {
				t.Fatalf("invalid tool calls: %v", err)
			}
			for _, call := range calls {
				pending[call.ID] = true
			}
			continue
		}
		if m.Role == "tool" {
			if !pending[m.ToolCallID] {
				t.Fatalf("orphan tool result %q", m.ToolCallID)
			}
			delete(pending, m.ToolCallID)
		}
	}
	if len(pending) != 0 {
		t.Fatalf("tool calls without results: %#v", pending)
	}
}

// ============================================================================
// Integration-style test: full compaction pipeline
// ============================================================================

func TestCompaction_OverheadAwareSplit(t *testing.T) {
	profile := ResolveContextProfile(nil, "gpt-4o", nil)
	largeBase := strings.Repeat("system ", 20000) // ~140K chars → large overhead
	msgs := makeTestMessages(308, 200)            // many small messages like user's log

	strategy := adjustCompactionStrategy(profile, largeBase, "", makeTestTools())
	old, recent := splitMessagesByTokenBudget(msgs, strategy.RecentBudgetTokens)
	if len(old) == 0 {
		old, recent = forceSplitOldRecent(msgs, strategy.RecentBudgetTokens)
	}
	if len(old) == 0 {
		t.Fatal("expected forced split when overhead consumes soft budget")
	}
	if len(recent) >= len(msgs) {
		t.Fatalf("recent should be shorter: %d vs %d", len(recent), len(msgs))
	}
	t.Logf("split with overhead: %d → %d messages, recentBudget=%d", len(msgs), len(recent), strategy.RecentBudgetTokens)
}

func TestCompaction_NoOpNotRecorded(t *testing.T) {
	lr := &LoopRunner{}
	profile := ResolveContextProfile(nil, "gpt-4o", nil)
	// Small payload below soft limit — should not compact
	msgs := makeTestMessages(4, 100)
	result := lr.PlanContext(PlanContextParams{
		Profile:    profile,
		Messages:   msgs,
		BaseSystem: "short",
		Tools:      makeTestTools(),
	})
	if result.DidCompact {
		t.Fatal("small payload should not compact")
	}
}

func TestPlanContext_TokenOnlyCompression_ReasonLabel(t *testing.T) {
	lr := &LoopRunner{}
	profile := ResolveContextProfile(nil, "gpt-4o", nil)
	// Create messages with large tool results: tool-compression reduces tokens
	// via compressToolResultsSmart but message count stays the same.
	bigContent := strings.Repeat("line of output data\n", 8000)
	msgs := []provider.ModelMessage{
		{Role: "user", Content: mustJSON("read file")},
		{Role: "assistant", ToolCalls: json.RawMessage(`[{"id":"tc1","type":"function","function":{"name":"read","arguments":"{}"}}]`)},
		{Role: "tool", Name: "read", Content: mustJSON(bigContent), ToolCallID: "tc1"},
		{Role: "user", Content: mustJSON("do something else")},
		{Role: "assistant", ToolCalls: json.RawMessage(`[{"id":"tc2","type":"function","function":{"name":"bash","arguments":"{}"}}]`)},
		{Role: "tool", Name: "bash", Content: mustJSON(bigContent), ToolCallID: "tc2"},
		{Role: "user", Content: mustJSON("more actions")},
		{Role: "assistant", ToolCalls: json.RawMessage(`[{"id":"tc3","type":"function","function":{"name":"read","arguments":"{}"}}]`)},
		{Role: "tool", Name: "read", Content: mustJSON(bigContent), ToolCallID: "tc3"},
		{Role: "user", Content: mustJSON("final action")},
		{Role: "assistant", ToolCalls: json.RawMessage(`[{"id":"tc4","type":"function","function":{"name":"bash","arguments":"{}"}}]`)},
		{Role: "tool", Name: "bash", Content: mustJSON(bigContent), ToolCallID: "tc4"},
	}
	result := lr.PlanContext(PlanContextParams{
		Profile:    profile,
		Messages:   msgs,
		BaseSystem: "short",
		Tools:      makeTestTools(),
	})
	if !result.DidCompact {
		t.Skip("did not trigger compaction — payload may be too small for this profile")
	}
	if len(result.Messages) == len(msgs) {
		// Message count unchanged → reason should be tool-compression, not truncate.
		if result.Reason != "tool-compression" {
			t.Fatalf("expected reason 'tool-compression' when message count unchanged, got %q", result.Reason)
		}
	}
}

func TestCompactMessagesTruncate_IdempotentAnnotation(t *testing.T) {
	msgs := makeTestMessages(10, 400)
	strategy := CompactionStrategy{RecentBudgetTokens: 1500}
	first := compactMessagesTruncate(msgs, strategy, true)
	second := compactMessagesTruncate(first, strategy, true)
	var c1, c2 string
	_ = json.Unmarshal(first[0].Content, &c1)
	_ = json.Unmarshal(second[0].Content, &c2)
	if c1 != c2 {
		t.Fatalf("annotation should be idempotent: %q vs %q", c1[:min(60, len(c1))], c2[:min(60, len(c2))])
	}
}

func TestNormalizeSplitCut_ToolChain(t *testing.T) {
	msgs := []provider.ModelMessage{
		{Role: "user", Content: mustJSON("q1")},
		{Role: "assistant", ToolCalls: json.RawMessage(`[{"id":"1","type":"function"}]`)},
		{Role: "tool", Name: "read", Content: mustJSON("out"), ToolCallID: "1"},
		{Role: "user", Content: mustJSON("q2")},
	}
	old, recent := splitMessagesByTokenBudget(msgs, 50)
	if len(recent) > 0 && recent[0].Role == "tool" {
		t.Fatalf("recent should not start with tool role, got %s", recent[0].Role)
	}
	_ = old
}

func TestEstimateCacheablePrefixTokens(t *testing.T) {
	base := strings.Repeat("stable system ", 1000)
	got := EstimateCacheablePrefixTokens(base)
	if got <= 0 {
		t.Fatal("expected positive cacheable estimate")
	}
}

func TestCompaction_FullPipeline(t *testing.T) {
	lr := &LoopRunner{}

	// Simulate a realistic context profile for gpt-4o (128k window)
	profile := ResolveContextProfile(nil, "gpt-4o", nil)
	// Override tier thresholds to trigger compaction for this test payload
	profile.TierToolCompressTokens = 80000
	profile.TierSummaryTokens = 100000
	profile.TierForceCompressTokens = 120000
	profile.ForceCompressTargetTokens = 50000
	t.Logf("profile: context=%d soft=%d hard=%d recent=%d useLLM=%v",
		profile.ContextWindowTokens, profile.SoftLimitTokens,
		profile.HardLimitTokens, profile.RecentBudgetTokens, profile.UseLLMSummary)

	// Create a conversation that exceeds the soft limit
	// Soft limit for gpt-4o (128k - 8192 - 4096 = 115712 * 0.75 = ~86784)
	// We need messages totaling > 86784 estimated tokens
	msgs := makeTestMessages(50, 3000) // 50 * 3000 bytes ≈ 150000 bytes

	result := lr.PlanContext(PlanContextParams{
		Profile:    profile,
		Messages:   msgs,
		BaseSystem: strings.Repeat("system prompt content ", 1000),
		Tools:      makeTestTools(),
	})

	t.Logf("pipeline: tokens=%d, soft=%d → didCompact=%v",
		result.TokensBefore, profile.SoftLimitTokens, result.DidCompact)

	if result.TokensBefore > profile.SoftLimitTokens {
		if !result.DidCompact {
			t.Fatal("should have triggered compaction")
		}
		if result.TokensAfter >= result.TokensBefore {
			t.Fatalf("compaction should reduce tokens: before=%d after=%d", result.TokensBefore, result.TokensAfter)
		}
		reduction := float64(result.TokensBefore-result.TokensAfter) / float64(result.TokensBefore) * 100
		t.Logf("compaction result: %d → %d tokens (%.1f%% reduction), %d → %d messages",
			result.TokensBefore, result.TokensAfter, reduction,
			len(msgs), len(result.Messages))
	}
}

func TestPlanContext_ForceEqualsTierThree(t *testing.T) {
	lr := &LoopRunner{}
	profile := &ModelContextProfile{
		ContextWindowTokens: 128_000,
		SoftLimitTokens:     90_000,
		HardLimitTokens:     110_000,
		RecentBudgetTokens:  40_000,
		UseLLMSummary:       false,
	}
	profile.ensureTierDefaults()
	msgs := makeTestMessages(20, 800) // well below soft limit
	forced := lr.PlanContext(PlanContextParams{Profile: profile, Messages: msgs, Force: true})
	if forced.Tier != 3 {
		t.Fatalf("Force must use tier 3, got %d", forced.Tier)
	}
	if !forced.DidCompact || !forced.CacheReset {
		t.Fatalf("Force should compact with cache reset: compact=%v reset=%v reason=%q", forced.DidCompact, forced.CacheReset, forced.Reason)
	}
}

func TestPlanContext_TierTwoCreatesSummaryCheckpoint(t *testing.T) {
	lr := &LoopRunner{}
	profile := &ModelContextProfile{
		ContextWindowTokens:       64_000,
		SoftLimitTokens:           38_000,
		HardLimitTokens:           46_000,
		RecentBudgetTokens:        8_000,
		UseLLMSummary:             false,
		PruneProtectToolTokens:    500,
		PruneMinimumReclaimTokens: 200,
		ToolMaxUncompressedBytes:  128,
		ToolResultTokenBudget:     1_000,
	}
	profile.ensureTierDefaults()
	// Land in Tier 2 band: >=50%W and <70%W.
	msgs := makeTestMessages(40, 2_500)
	result := lr.PlanContext(PlanContextParams{Profile: profile, Messages: msgs})
	if result.TokensBefore < profile.TierSummaryTokens {
		t.Skipf("payload below tier-2 threshold: tokens=%d summary=%d", result.TokensBefore, profile.TierSummaryTokens)
	}
	if result.TokensBefore >= profile.TierForceCompressTokens {
		t.Skipf("payload already tier-3: tokens=%d force=%d", result.TokensBefore, profile.TierForceCompressTokens)
	}
	if result.Tier != 2 {
		t.Fatalf("expected tier 2, got %d tokens=%d", result.Tier, result.TokensBefore)
	}
	if !result.DidCompact {
		t.Fatal("tier 2 should compact")
	}
	if result.CacheReset && result.SessionSummary == "" && len(result.Messages) >= len(msgs) {
		t.Fatal("summary large compaction should shrink messages or produce summary")
	}
}

func TestCapacityKnobsScaleWithWindow(t *testing.T) {
	cases := []struct {
		window int
		keep   int
		budget int
		l1     int
	}{
		{64_000, 3, 8_000, 6_000},
		{128_000, 4, 20_000, 10_000},
		{256_000, 5, 40_000, 16_000},
		{512_000, 6, 80_000, 24_000},
		{1_000_000, 8, 160_000, 40_000},
	}
	for _, tt := range cases {
		p := &ModelContextProfile{ContextWindowTokens: tt.window}
		p.ensureTierDefaults()
		if p.ToolKeepExchanges != tt.keep {
			t.Fatalf("window=%d keep=%d want %d", tt.window, p.ToolKeepExchanges, tt.keep)
		}
		if p.ToolResultTokenBudget != tt.budget {
			t.Fatalf("window=%d budget=%d want %d", tt.window, p.ToolResultTokenBudget, tt.budget)
		}
		if p.MaxSummaryChars != tt.l1 {
			t.Fatalf("window=%d l1=%d want %d", tt.window, p.MaxSummaryChars, tt.l1)
		}
	}
}

func TestDetectCompactionTierBoundaries(t *testing.T) {
	p := &ModelContextProfile{ContextWindowTokens: 100_000}
	p.ensureTierDefaults()
	s := adjustCompactionStrategy(p, "", "", nil)
	if DetectCompactionTier(s.TierToolCompressTokens-1, s) != 0 {
		t.Fatal("below 30% should be tier 0")
	}
	if DetectCompactionTier(s.TierToolCompressTokens, s) != 1 {
		t.Fatal("at 30% should be tier 1")
	}
	if DetectCompactionTier(s.TierSummaryTokens, s) != 2 {
		t.Fatal("at 50% should be tier 2")
	}
	if DetectCompactionTier(s.TierForceCompressTokens, s) != 3 {
		t.Fatal("at 70% should be tier 3")
	}
}

func TestStablePrefixHashStableAcrossAppendOnlyTurns(t *testing.T) {
	tools := []provider.ToolDefinition{{Name: "read", Description: "read a file"}}
	s1 := ComputeStablePrefixSnapshot("L0", "checkpoint-A", tools, 1, "")
	s2 := ComputeStablePrefixSnapshot("L0", "checkpoint-A", tools, 1, s1.Hash)
	if s2.PrefixHashChanged || s1.Hash != s2.Hash {
		t.Fatalf("append-only turns must keep prefix hash: %s vs %s", s1.Hash, s2.Hash)
	}
	s3 := ComputeStablePrefixSnapshot("L0", "checkpoint-B", tools, 2, s2.Hash)
	if !s3.PrefixHashChanged {
		t.Fatal("summary epoch change must flip prefix hash")
	}
}

func TestStablePrefixHashIgnoresVolatileMemoryBlock(t *testing.T) {
	tools := []provider.ToolDefinition{{Name: "read", Description: "read a file"}}
	// Only the per-turn volatile memory block (Last Question / Last Response)
	// differs — the compaction checkpoint is identical.
	l1a := composeL1Summary("graph facts\n\n### Last Response\nprev answer\n\n### Last Question\nq1", "checkpoint")
	l1b := composeL1Summary("graph facts\n\n### Last Response\nprev answer\n\n### Last Question\nq2", "checkpoint")
	sa := ComputeStablePrefixSnapshot("L0", l1a, tools, 1, "")
	sb := ComputeStablePrefixSnapshot("L0", l1b, tools, 1, sa.Hash)
	if sa.Hash != sb.Hash || sb.PrefixHashChanged {
		t.Fatalf("volatile memory churn must not flip the prefix hash: %s vs %s", sa.Hash, sb.Hash)
	}
	// The immutable compaction checkpoint must flip it.
	l1c := composeL1Summary("graph facts\n\n### Last Question\nq2", "checkpoint-B")
	sc := ComputeStablePrefixSnapshot("L0", l1c, tools, 1, sb.Hash)
	if !sc.PrefixHashChanged {
		t.Fatal("compaction checkpoint change must flip the prefix hash")
	}
}
