package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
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

// previousSessionSummary summarizes the last conversation in the same
// directory (3-day window, store layer) so a new conversation starts with a
// digest of what happened before — never the raw messages. Runs on the first
// turn only (task run count == 1). Returns "" when there is no previous
// session or the summary failed; failure never blocks the turn.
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
	msgs, err := st.GetMessages(prev.SessionID, "", 1000)
	if err != nil {
		slog.Warn("previous session load failed", "session", string(prev.SessionID), "err", err)
		return ""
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
		return ""
	}
	summary, err := lr.summarizeConversation(ctx, p, modelID, filtered)
	if err != nil || strings.TrimSpace(summary) == "" {
		if err != nil {
			slog.Warn("previous session summarize failed", "session", string(prev.SessionID), "err", err)
		}
		return ""
	}
	summary = truncateText(strings.TrimSpace(summary), maxPreviousSummaryChars)
	title := strings.TrimSpace(prev.Title)
	if title == "" {
		title = "上一会话"
	}
	return fmt.Sprintf("### %s\n%s", title, summary)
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

	sumCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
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
