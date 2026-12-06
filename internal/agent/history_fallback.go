package agent

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/provider"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

// fallbackHistoryTurns controls how many previous user turns are included
// when memory is disabled and L1 compaction summary is empty. This prevents
// the model from losing all context about prior conversation.
const fallbackHistoryTurns = 3

// fallbackSummaryThresholdTokens gates the hybrid fallback summarization:
// fallback history below this estimate is still sent verbatim (no extra LLM
// call, no added latency); only larger history is summarized into L1.
const fallbackSummaryThresholdTokens = 2000

// isTurnStartUserMessage reports whether the message is a real user input that
// can begin a turn: a user message with text or attached files (tool-result
// user messages never qualify). File-only prompts (attachments without text)
// must still be recognized — otherwise no turn start is found and the request
// falls back to a degraded path. Loop-injected internal messages (older
// builds' finish-marker nudges) are not user input — they continue the
// current turn.
func isTurnStartUserMessage(m *session.MessageWithParts) bool {
	if m.Info.Role != session.RoleUser {
		return false
	}
	if isInternalMessage(m) {
		return false
	}
	return hasTextPart(m) || hasFilePart(m)
}

func hasFilePart(m *session.MessageWithParts) bool {
	for _, p := range m.Parts {
		if p.Type == session.PartFile {
			return true
		}
	}
	return false
}

// fallbackTailTurns returns the index where the most recent maxTurns user turns
// begin — the degraded-path replacement for sending the full history when the
// current turn start cannot be determined (findTurnStartIndex returned -1).
// Returns 0 only when no user turn exists at all (a session that short has no
// history to blow up).
func fallbackTailTurns(messages []*session.MessageWithParts, maxTurns int) int {
	if maxTurns <= 0 {
		return 0
	}
	found := 0
	for i := len(messages) - 1; i >= 0; i-- {
		if isTurnStartUserMessage(messages[i]) {
			found++
			if found >= maxTurns {
				return i
			}
		}
	}
	for i := 0; i < len(messages); i++ {
		if isTurnStartUserMessage(messages[i]) {
			return i
		}
	}
	return 0
}

// estimateHistoryTokens gives a rough token estimate (≈4 chars per token) of
// the raw payload of the given messages, used to gate fallback summarization.
func estimateHistoryTokens(messages []*session.MessageWithParts) int {
	var chars int
	for _, msg := range messages {
		for _, p := range msg.Parts {
			chars += len(p.Data)
		}
	}
	return chars / 4
}

// summarizeFallbackHistory implements the hybrid fallback: when the fallback
// history (the turns prependFallbackHistory would carry verbatim) is small it
// is left as-is ("" , false); when it exceeds the token threshold it is
// summarized with the regular compaction summarizer so the request stays
// smooth instead of jumping from "current turn only" to "three full turns".
// Any failure falls back to verbatim history.
func (lr *LoopRunner) summarizeFallbackHistory(
	ctx context.Context,
	p provider.Provider,
	chatModelID string,
	profile *ModelContextProfile,
	baseSystem string,
	tools []provider.ToolDefinition,
	messages []*session.MessageWithParts,
	turnStartIdx int,
	itemRef summaryItemRef,
) (string, bool) {
	if p == nil || turnStartIdx <= 0 {
		return "", false
	}
	starts := findPreviousTurnStarts(messages, turnStartIdx, fallbackHistoryTurns)
	if len(starts) == 0 {
		return "", false
	}
	history := messages[starts[0]:turnStartIdx]
	if estimateHistoryTokens(history) <= fallbackSummaryThresholdTokens {
		return "", false
	}
	strategy := adjustCompactionStrategy(profile, baseSystem, "", tools)
	strategy.UseLLMSummary = true
	summary, err := lr.llmSummarizeMessages(ctx, p, chatModelID, convertMessages(history, messageConvertOpts{}), strategy, "", itemRef)
	if err != nil {
		slog.Warn("fallback history summarize failed, keeping verbatim history", "err", err)
		return "", false
	}
	summary = strings.TrimSpace(summary)
	if summary == "" {
		return "", false
	}
	return summary, true
}

// findPreviousTurnStarts finds indices of previous user turns (with text parts)
// before turnStartIdx. Returns indices in descending order (most recent first),
// up to maxTurns entries.
func findPreviousTurnStarts(messages []*session.MessageWithParts, turnStartIdx int, maxTurns int) []int {
	if turnStartIdx <= 0 || maxTurns <= 0 {
		return nil
	}
	var starts []int
	// Scan backwards from turnStartIdx - 1 looking for real user inputs.
	i := turnStartIdx - 1
	for i >= 0 && len(starts) < maxTurns {
		if isTurnStartUserMessage(messages[i]) {
			starts = append(starts, i)
			i--
		} else {
			// Skip assistant/tool-result messages.
			i--
		}
	}
	// Reverse so most-oldest first (chronological order).
	for l, r := 0, len(starts)-1; l < r; l, r = l+1, r-1 {
		starts[l], starts[r] = starts[r], starts[l]
	}
	return starts
}

// previousTurnMessages extracts complete turn messages from startIdx to the end
// of that turn (the message just before the next turnStartIdx or end of messages).
func previousTurnMessages(messages []*session.MessageWithParts, startIdx int, nextStartIdx int) []*session.MessageWithParts {
	end := nextStartIdx
	if end <= 0 || end > len(messages) {
		end = len(messages)
	}
	return messages[startIdx:end]
}

func hasTextPart(m *session.MessageWithParts) bool {
	for _, p := range m.Parts {
		if p.Type == session.PartText {
			var data session.TextPartData
			if json.Unmarshal(p.Data, &data) == nil && data.Text != "" {
				return true
			}
		}
	}
	return false
}

// prependFallbackHistory builds a message slice that includes the N most recent
// complete user turns before turnStartIdx, followed by the current turn. This is
// used as a fallback when memory is disabled and no L1 summary exists, so the
// model doesn't lose all conversation context.
// The returned slice always ends with messages[turnStartIdx:] (current turn).
func prependFallbackHistory(messages []*session.MessageWithParts, turnStartIdx int, l1Summary string) []*session.MessageWithParts {
	// Only activate fallback when L1 is completely empty.
	if l1Summary != "" || turnStartIdx <= 0 {
		return messages[turnStartIdx:]
	}
	turnStarts := findPreviousTurnStarts(messages, turnStartIdx, fallbackHistoryTurns)
	if len(turnStarts) == 0 {
		return messages[turnStartIdx:]
	}

	// Collect all messages from the earliest previous turn through the current turn.
	var history []*session.MessageWithParts
	for i, start := range turnStarts {
		nextStart := turnStartIdx
		if i < len(turnStarts)-1 {
			nextStart = turnStarts[i+1]
		}
		history = append(history, previousTurnMessages(messages, start, nextStart)...)
	}
	// Append the current turn.
	history = append(history, messages[turnStartIdx:]...)
	return history
}
