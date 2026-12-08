package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/provider"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

// previousSessionBlockTitle is the L1 block title carrying the previous
// session's summary into a new conversation's first turn.
const previousSessionBlockTitle = "## 上次会话摘要"

// maxPreviousSummaryChars bounds the injected summary so the whole block stays
// within ~4K tokens. The summarizer is also asked for a short output; this is
// the hard cut-off.
const maxPreviousSummaryChars = 6000

// isTaskSessionType reports whether the session type participates in task-run
// tracking and previous-session lookup (same filter as GetRecentTaskSummaries:
// note/index/search/callgraph are internal helper sessions, not user tasks).
func isTaskSessionType(sessionType string) bool {
	switch sessionType {
	case "note", "index", "search", "callgraph":
		return false
	}
	return true
}

// isInternalMessage reports whether the message was injected by the loop
// itself rather than typed by the user (kept for messages persisted by older
// builds). Such messages must never start a turn — they extend the current one.
func isInternalMessage(m *session.MessageWithParts) bool {
	return m != nil && m.Info.Metadata != nil && m.Info.Metadata.Internal
}

// isTurnEndAt reports whether the turn ends at message index i. A turn-end
// assistant followed immediately by a loop-injected internal message has not
// really ended: the internal message extends the same turn, and the turn start
// must stay at the original task so the request keeps its context.
func isTurnEndAt(messages []*session.MessageWithParts, i int) bool {
	if i < 0 || i >= len(messages) || !isTurnEndAssistantMessage(messages[i]) {
		return false
	}
	if i+1 < len(messages) && isInternalMessage(messages[i+1]) {
		return false
	}
	return true
}

// previousSessionSummary returns the carry-over digest of the last conversation
// in the same directory (3-day window, store layer) so a new conversation starts
// with a digest of what happened before — never the raw messages. Runs on the
// first turn only (task run count == 1).
//
// The digest is read from the previous session's persisted task_summary: an
// agent-written summary wins, otherwise the automatic "[handoff] " digest
// written when that turn ended. Reading is a single DB lookup, so the first turn
// is never blocked by a summarizer call. When nothing usable is stored (previous
// turn crashed, or its summarizer failed) this turn gets a mechanical digest of
// the previous message tail right away, while a background summarizer refreshes
// the real digest for the next conversation.
func (lr *LoopRunner) previousSessionSummary(
	ctx context.Context,
	p provider.Provider,
	modelID string,
	sessionID session.SessionID,
	dataDir string,
) string {
	st := lr.storeOf(ctx)
	if st == nil {
		return ""
	}
	prev, err := st.GetPreviousSessionInDir(dataDir, sessionID)
	if err != nil || prev == nil {
		if err != nil {
			slog.Warn("previous session lookup failed", "session", string(sessionID), "err", err)
		}
		return ""
	}
	title := strings.TrimSpace(prev.Title)
	if title == "" {
		title = "上一会话"
	}
	if summary, ok := session.HandoffSummaryText(prev.TaskSummary); ok {
		return fmt.Sprintf("### %s\n%s", title, truncateText(summary, maxPreviousSummaryChars))
	}
	// No stored digest (previous turn crashed, or its summarizer failed): do not
	// block this turn on a summarizer, but never start empty-handed — inject a
	// mechanical digest of the previous message tail and refresh the real digest
	// in the background for the next conversation.
	lr.scheduleHandoffSummary(ctx, p, modelID, prev.SessionID)
	if msgs, err := st.GetMessages(prev.SessionID, "", 1000); err == nil {
		cutoff := session.Now() - session.TaskRunSummaryWindowMs
		filtered := make([]*session.MessageWithParts, 0, len(msgs))
		for _, m := range msgs {
			if m.Info.CreatedAt >= cutoff {
				filtered = append(filtered, m)
			}
		}
		if digest := mechanicalHandoffDigest(prev.Title, filtered); digest != "" {
			return fmt.Sprintf("### %s\n%s", title, truncateText(digest, maxPreviousSummaryChars))
		}
	}
	return ""
}

// handoffSummaryTimeout bounds the background handoff summarizer. It is larger
// than the old in-turn budget because nothing waits on it, and a reasoning
// model may take a while before its first token.
const handoffSummaryTimeout = 180 * time.Second

// handoffInFlight guards against duplicate background summarizers for the same
// session (turn end + first turn of a new conversation may both schedule one).
var handoffInFlight sync.Map

// handoffCovered records the last message ID a session's handoff digest covered,
// so a turn that adds nothing new does not trigger another summarizer call.
// Process-local: after a restart one extra digest per session is generated,
// which is harmless.
var handoffCovered sync.Map

// handoffFailures counts consecutive summarizer failures per session. An
// interrupted or slow turn can make the summarizer fail repeatedly (provider
// timeout, upstream hiccup, network blip); after the first failure the digest
// is written mechanically from the message tail so a new conversation still has
// something to carry over, and once the same message set has failed twice the
// summarizer is not retried until the session gets new messages.
var handoffFailures sync.Map

// handoffAttempted records the last message ID for which a summarizer attempt
// failed, so retrying is only worth doing when the session has new content.
var handoffAttempted sync.Map

// scheduleHandoffSummary generates the session's handoff digest in the
// background and persists it as task_summary with the "[handoff] " prefix, so
// the next conversation can carry it over without paying for a summarizer call
// on its first turn. Safe to call when a summary already exists (the agent's own
// summary always wins and is left untouched). The loop's own context is not
// reused — it is cancelled when the turn ends.
func (lr *LoopRunner) scheduleHandoffSummary(
	ctx context.Context,
	p provider.Provider,
	modelID string,
	sessionID session.SessionID,
) {
	if lr == nil || p == nil || sessionID == "" {
		return
	}
	st := lr.storeOf(ctx)
	if st == nil {
		return
	}
	if _, busy := handoffInFlight.LoadOrStore(sessionID, struct{}{}); busy {
		return // a digest for this session is already being generated
	}
	bg := context.WithoutCancel(ctx)
	go func() {
		defer handoffInFlight.Delete(sessionID)
		defer func() {
			if r := recover(); r != nil {
				slog.Warn("handoff summary panic", "session", string(sessionID), "panic", r)
			}
		}()

		sess, err := st.Get(sessionID)
		if err != nil || sess == nil {
			return
		}
		// A summary written by the agent itself is authoritative; never
		// overwrite it with an automatic digest.
		if _, ok := session.HandoffSummaryText(sess.TaskSummary); ok &&
			!strings.HasPrefix(strings.TrimSpace(sess.TaskSummary), session.HandoffSummaryPrefix) {
			return
		}
		msgs, err := st.GetMessages(sessionID, "", 1000)
		if err != nil {
			slog.Warn("handoff summary load failed", "session", string(sessionID), "err", err)
			return
		}
		// Nothing new since the last digest — skip the summarizer call.
		if len(msgs) == 0 {
			return
		}
		lastMsgID := string(msgs[len(msgs)-1].Info.ID)
		if covered, seen := handoffCovered.Load(sessionID); seen && covered == lastMsgID {
			return
		}
		// Only messages inside the 3-day window are summarized — older detail is
		// dropped entirely, not truncated into the summary.
		cutoff := session.Now() - session.TaskRunSummaryWindowMs
		filtered := make([]*session.MessageWithParts, 0, len(msgs))
		for _, m := range msgs {
			if m.Info.CreatedAt >= cutoff {
				filtered = append(filtered, m)
			}
		}
		if len(filtered) == 0 {
			return
		}
		// Failures: the turn may have been interrupted mid-way (provider error,
		// abort, crash recovery) so the summarizer can fail — even repeatedly.
		// Never leave the next conversation without a digest: after the first
		// failure write a mechanical digest from the message tail (a new
		// conversation gets something to carry over); once the same message set
		// failed twice, stop retrying until the session gets new messages, so a
		// dead provider does not burn a background request per turn.
		fails := 0
		if v, ok := handoffFailures.Load(sessionID); ok {
			fails, _ = v.(int)
		}
		sameMessageSet := false
		if attempt, seen := handoffAttempted.Load(sessionID); seen {
			sameMessageSet = attempt == lastMsgID
		}
		var summary string
		if fails < 2 || !sameMessageSet {
			timeout := handoffSummaryTimeout
			if fails >= 1 {
				timeout = handoffSummaryRetryTimeout
			}
			summary, err = lr.summarizeConversationTimeout(bg, p, modelID, filtered, timeout)
			if err != nil || strings.TrimSpace(summary) == "" {
				if err != nil {
					slog.Warn("handoff summary failed", "session", string(sessionID),
						"attempt", fails+1, "err", err)
				}
				handoffFailures.Store(sessionID, fails+1)
				handoffAttempted.Store(sessionID, lastMsgID)
				// Fall through to the mechanical digest below.
			} else {
				handoffFailures.Delete(sessionID)
				handoffAttempted.Delete(sessionID)
			}
		}
		summary = strings.TrimSpace(summary)
		if summary == "" {
			summary = mechanicalHandoffDigest(sess.Title, filtered)
			if summary == "" {
				return
			}
			if err := st.SetHandoffSummary(sessionID, summary); err != nil {
				slog.Warn("handoff summary write failed", "session", string(sessionID), "err", err)
				return
			}
			slog.Info("handoff summary written (mechanical fallback)",
				"session", string(sessionID), "chars", len(summary), "attempt", fails+1)
			return
		}
		summary = truncateText(summary, maxPreviousSummaryChars)
		if err := st.SetHandoffSummary(sessionID, summary); err != nil {
			slog.Warn("handoff summary write failed", "session", string(sessionID), "err", err)
			return
		}
		handoffCovered.Store(sessionID, lastMsgID)
		slog.Info("handoff summary written", "session", string(sessionID), "chars", len(summary))
	}()
}

// handoffSummaryRetryTimeout is the shorter deadline used once a summarizer
// attempt already failed, so a chronically slow provider does not keep a
// background request alive for three minutes per turn.
const handoffSummaryRetryTimeout = 60 * time.Second

// mechanicalHandoffDigest builds a digest without the summarizer: the last user
// request plus the last assistant reply (agent-written, budget-limited). Used
// when summarization fails so the next conversation still knows where the last
// one left off — including the case where the turn was interrupted before the
// assistant produced anything.
func mechanicalHandoffDigest(title string, msgs []*session.MessageWithParts) string {
	var lastUser, lastAssistant string
	for _, m := range msgs {
		if m == nil || isInternalMessage(m) {
			continue
		}
		var text strings.Builder
		for _, part := range m.Parts {
			if part.Type != session.PartText {
				continue
			}
			var data session.TextPartData
			if err := json.Unmarshal(part.Data, &data); err != nil {
				continue
			}
			text.WriteString(data.Text)
		}
		body := strings.TrimSpace(text.String())
		if body == "" {
			continue
		}
		switch m.Info.Role {
		case session.RoleUser:
			lastUser = body
		case session.RoleAssistant:
			lastAssistant = body
		}
	}
	if lastUser == "" && lastAssistant == "" {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("（自动生成的简要衔接摘要：上次会话总结调用失败，以下为对话末尾内容）\n")
	if t := strings.TrimSpace(title); t != "" {
		sb.WriteString("- 会话标题：" + t + "\n")
	}
	if lastUser != "" {
		sb.WriteString("- 最后的用户请求：" + truncateText(lastUser, 500) + "\n")
	}
	if lastAssistant != "" {
		sb.WriteString("- 最后的助手回复（节选）：" + truncateText(lastAssistant, 1200) + "\n")
	} else {
		sb.WriteString("- 该轮在助手回复前中断，任务可能未完成\n")
	}
	return sb.String()
}

// summarizeConversation summarizes one conversation's messages with the
// summarizer model (settings pick wins, else the heuristic; falls back to the
// session model). Output is a tight digest — key points only — so a new
// conversation knows what happened before without the raw detail in context.
func (lr *LoopRunner) summarizeConversation(
	ctx context.Context,
	p provider.Provider,
	chatModelID string,
	msgs []*session.MessageWithParts,
) (string, error) {
	return lr.summarizeConversationTimeout(ctx, p, chatModelID, msgs, 45*time.Second)
}

// summarizeConversationTimeout is summarizeConversation with an explicit
// deadline for the summarizer request.
func (lr *LoopRunner) summarizeConversationTimeout(
	ctx context.Context,
	p provider.Provider,
	chatModelID string,
	msgs []*session.MessageWithParts,
	timeout time.Duration,
) (string, error) {
	if p == nil {
		return "", fmt.Errorf("no provider")
	}
	history := renderMessagesForSummary(convertMessages(msgs, messageConvertOpts{}))
	if strings.TrimSpace(history) == "" {
		return "", fmt.Errorf("empty history")
	}
	summaryModel := lr.summarizerModelOverride()
	if summaryModel == "" {
		summaryModel = selectSummarizerModel(p.ID(), chatModelID)
	}
	summaryProvider := p
	if summaryModel != chatModelID {
		if lr.Registry == nil {
			summaryModel = chatModelID
		} else if sp := lr.Registry.ResolveProvider(summaryModel); sp != nil {
			summaryProvider = sp
		} else {
			summaryModel = chatModelID
		}
	}

	const maxHistoryChars = 24000
	if len(history) > maxHistoryChars {
		history = history[:maxHistoryChars] + "\n...(更早内容已截断)"
	}
	prompt := fmt.Sprintf(
		"以下是一次会话的完整过程。请挑重点总结归纳，供下一次会话衔接参考：任务目标、"+
			"做了什么（涉及的文件路径、模块、命令等具体细节）、关键决策与结论、尚未完成的事项。"+
			"只写要点，不要逐轮复述对话。用简体中文，不超过 2500 字。\n\n%s", history)
	promptJSON, _ := json.Marshal(prompt)

	sumCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req := provider.StreamRequest{
		Model: summaryModel,
		BaseSystem: "你是一个精确的会话内容总结生成器。输出简洁、可执行的要点总结，" +
			"重点是做了什么、关键结论与未完成事项。使用简体中文撰写。",
		Messages: []provider.ModelMessage{
			{Role: "user", Content: promptJSON},
		},
		Abort: sumCtx,
	}
	ch, err := summaryProvider.StreamChat(sumCtx, req)
	if err != nil {
		return "", err
	}
	var summary strings.Builder
	for evt := range ch {
		switch evt.Type {
		case provider.EventTextDelta:
			summary.WriteString(evt.Text)
		case provider.EventError:
			return "", fmt.Errorf("%s", evt.Error)
		}
	}
	return summary.String(), nil
}
