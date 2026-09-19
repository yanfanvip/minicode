package agent

import (
	"encoding/json"

	"github.com/prasenjeet-symon/minicode/internal/session"
)

// fallbackHistoryTurns controls how many previous user turns are included
// when memory is disabled and L1 compaction summary is empty. This prevents
// the model from losing all context about prior conversation.
const fallbackHistoryTurns = 3

// findPreviousTurnStarts finds indices of previous user turns (with text parts)
// before turnStartIdx. Returns indices in descending order (most recent first),
// up to maxTurns entries.
func findPreviousTurnStarts(messages []*session.MessageWithParts, turnStartIdx int, maxTurns int) []int {
	if turnStartIdx <= 0 || maxTurns <= 0 {
		return nil
	}
	var starts []int
	// Scan backwards from turnStartIdx - 1 looking for user messages with text.
	i := turnStartIdx - 1
	for i >= 0 && len(starts) < maxTurns {
		if messages[i].Info.Role == session.RoleUser && hasTextPart(messages[i]) {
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
