package agent

import (
	"context"
	"encoding/json"
	"hash/fnv"
	"log/slog"
	"strconv"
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

// turnStartFreeze 冻结当前 turn 的发送范围起点（P1：同 turn 每 step 范围一致）。
//
// findTurnStartIndex 每 step 都要扫描消息尾部（悬空 tool 链、turn 边界），
// 同一 turn 内不同 step 的尾部状态不同，起点可能漂移 → 发送范围变化 →
// 本应稳定的前缀 hash 翻转。冻结后：同 turn 内所有 step 复用首次计算的
// 起点，只有新 turn（新用户输入）或冻结锚点失效（compaction 截断/删除）
// 才重新计算。
type turnStartFreeze struct {
	idx  int
	id   session.MessageID
	// turn 起点未知（fresh < 0）时的降级发送起点，同样按 ID 锚定冻结——
	// fallbackTailTurns 依赖消息尾部，未冻结会与 findTurnStartIndex 一样漂移。
	degraded   int
	degradedID session.MessageID
}

// resolveTurnStart 返回本 step 应使用的 turn 起点：
//   - 未冻结（idx < 0）→ 计算并用消息 ID 锚定；
//   - 锚点消息仍在且仍是 turn 起点 → 原样复用；
//   - 锚点失效（compaction 截断/删除）→ 重新计算并重置降级起点。
//
// 返回 -1 表示 turn 起点未知，调用方的降级分支应使用 freeze.degraded。
func resolveTurnStart(messages []*session.MessageWithParts, freeze *turnStartFreeze) int {
	if freeze.idx >= 0 && freeze.idx < len(messages) &&
		messages[freeze.idx].Info.ID == freeze.id &&
		isTurnStartUserMessage(messages[freeze.idx]) {
		return freeze.idx
	}
	fresh := findTurnStartIndex(messages)
	freeze.idx = fresh
	if fresh >= 0 {
		freeze.id = messages[fresh].Info.ID
		// 新 turn 开始，上一 turn 的降级起点不再适用。
		freeze.degraded = -1
		freeze.degradedID = ""
		return fresh
	}
	// 起点未知：冻结降级起点（ID 锚定，compaction 截断后失效重算）。
	if freeze.degraded >= 0 && freeze.degraded < len(messages) &&
		messages[freeze.degraded].Info.ID == freeze.degradedID {
		return fresh
	}
	d := fallbackTailTurns(messages, fallbackHistoryTurns)
	freeze.degraded = d
	if d >= 0 && d < len(messages) {
		freeze.degradedID = messages[d].Info.ID
	}
	return fresh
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

// fallbackSummaryCache 缓存同 turn 内已生成的 fallback 历史摘要。
//
// fallback 路径在每个 step 都会走到（无状态请求全量重发），而 history 在
// 同一 turn 内字节不变：没有缓存时每 step 都要多打一次 LLM 摘要调用（延迟+
// 费用），且各 step 摘要措辞不同 → 注入的「## 历史对话摘要」块字节漂移 →
// 首条 user 消息前缀翻转，provider KV cache 全量失效。
// key 含 session、turn 起点锚点与 history 内容 hash：换 turn、compaction
// 截断或历史被改写都会自然失效重算；摘要失败不写缓存（下 step 可重试）。
type fallbackSummaryCache struct {
	key     string
	summary string
	ok      bool
}

// fallbackSummaryCacheKey 为当前 fallback history 生成缓存 key：
// session + history（消息 ID + parts 内容）fnv64a。内容变则 hash 变，
// 换 turn / compaction 截断 / 历史改写都会自然失效。
func fallbackSummaryCacheKey(sessionID session.SessionID, history []*session.MessageWithParts) string {
	h := fnv.New64a()
	for _, msg := range history {
		_, _ = h.Write([]byte(msg.Info.ID))
		_, _ = h.Write([]byte{0})
		for _, p := range msg.Parts {
			_, _ = h.Write(p.Data)
			_, _ = h.Write([]byte{0})
		}
	}
	return string(sessionID) + "|" + strconv.FormatUint(h.Sum64(), 16)
}

// summarizeFallbackHistory implements the hybrid fallback: when the fallback
// history (the turns prependFallbackHistory would carry verbatim) is small it
// is left as-is ("" , false); when it exceeds the token threshold it is
// summarized with the regular compaction summarizer so the request stays
// smooth instead of jumping from "current turn only" to "three full turns".
// Any failure falls back to verbatim history.
// cache（可为 nil）按 history 内容缓存结果，同 turn 内多 step 只调一次 LLM。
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
	cache *fallbackSummaryCache,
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
	if cache != nil && cache.ok {
		if cache.key == fallbackSummaryCacheKey(itemRef.SessionID, history) {
			return cache.summary, true
		}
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
	if cache != nil {
		cache.key = fallbackSummaryCacheKey(itemRef.SessionID, history)
		cache.summary = summary
		cache.ok = true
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
