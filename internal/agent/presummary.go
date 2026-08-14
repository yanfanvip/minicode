package agent

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"unicode/utf8"

	"github.com/prasenjeet-symon/minicode/internal/id"
	"github.com/prasenjeet-symon/minicode/internal/provider"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

const (
	// MaxPreSummaryHistoryChars caps history text fed to the pre-summary LLM.
	MaxPreSummaryHistoryChars = 24_000
	// MaxTaskContextChars caps the Task Context section written into L1.
	MaxTaskContextChars = 4_500
	// MaxPreSummaryContentChars caps the pre-summary text persisted as an assistant message.
	MaxPreSummaryContentChars = 1500
	taskContextHeader         = "## Task Context"
)

var preSummaryContinuePatterns = []string{
	"继续", "接着", "然后呢", "然后", "再", "上面", "刚才",
	"continue", "keep going", "go on",
}

var preSummaryRefPatterns = []string{
	"这个", "那个", "上面", "刚才", "之前", "上一个", "同上",
	"this", "that", "previous", "above",
}

var preSummaryCodeKeywords = []string{
	"文件", "函数", "方法", "类", "改", "修", "实现", "bug", "报错", "错误",
	"代码", "路径", "接口", "模块", "组件", "测试", "提交", "分支",
	"read", "write", "fix", "diff", "commit", "function", "class", "file",
	".go", ".ts", ".tsx", ".js", ".py", ".java", ".vue", ".md",
}

// needsPreSummary decides whether an extra LLM call to extract task context is worthwhile.
// Rule-based only — no LLM for the gate itself.
func needsPreSummary(currentQuestion string, history []*session.MessageWithParts) bool {
	currentQuestion = strings.TrimSpace(currentQuestion)
	if currentQuestion == "" {
		return false
	}
	if !hasPriorConversation(history) {
		return false
	}
	lower := strings.ToLower(currentQuestion)
	for _, p := range preSummaryContinuePatterns {
		if strings.Contains(currentQuestion, p) || strings.Contains(lower, strings.ToLower(p)) {
			return true
		}
	}
	for _, p := range preSummaryRefPatterns {
		if strings.Contains(currentQuestion, p) || strings.Contains(lower, strings.ToLower(p)) {
			return true
		}
	}
	if containsCodeKeyword(currentQuestion) {
		return true
	}
	if utf8.RuneCountInString(currentQuestion) < 10 {
		return false
	}
	return true
}

func hasPriorConversation(history []*session.MessageWithParts) bool {
	if len(history) == 0 {
		return false
	}
	lastUserIdx := findLastTextUserMessageIndex(history)
	if lastUserIdx <= 0 {
		return false
	}
	return true
}

func containsCodeKeyword(q string) bool {
	lower := strings.ToLower(q)
	for _, k := range preSummaryCodeKeywords {
		if strings.Contains(q, k) || strings.Contains(lower, strings.ToLower(k)) {
			return true
		}
	}
	return false
}

// stripLastQAFromMemory removes the ephemeral Last Response / Last Question blocks
// that were appended for continuity. Graph memory facts are preserved.
func stripLastQAFromMemory(memoryText string) string {
	memoryText = strings.TrimSpace(memoryText)
	if memoryText == "" {
		return ""
	}
	markers := []string{"\n\n### Last Response\n", "\n\n### Last Question\n", "### Last Response\n", "### Last Question\n"}
	cut := -1
	for _, m := range markers {
		if i := strings.Index(memoryText, m); i >= 0 {
			if cut < 0 || i < cut {
				cut = i
			}
		}
	}
	if cut < 0 {
		return memoryText
	}
	return strings.TrimSpace(memoryText[:cut])
}

func formatTaskContextAddendum(summary string) string {
	summary = strings.TrimSpace(summary)
	if summary == "" {
		return ""
	}
	if strings.Contains(summary, taskContextHeader) {
		return summary
	}
	return taskContextHeader + "\n\n" + summary
}

func capTaskContextText(summary string) string {
	summary = strings.TrimSpace(summary)
	if len(summary) <= MaxTaskContextChars {
		return summary
	}
	return truncateWithNotice(summary, MaxTaskContextChars)
}

// PreSummarizeBeforeLoop extracts task-relevant context from recent history and
// merges it into CompactionSummary. Returns the merged summary, the raw pre-summary text
// (capped to MaxPreSummaryContentChars), and whether extraction succeeded.
func (lr *LoopRunner) PreSummarizeBeforeLoop(
	ctx context.Context,
	p provider.Provider,
	chatModelID string,
	currentQuestion string,
	history []*session.MessageWithParts,
	priorSummary string,
) (mergedSummary string, preSummaryText string, ok bool) {
	currentQuestion = strings.TrimSpace(currentQuestion)
	if currentQuestion == "" || p == nil {
		return priorSummary, "", false
	}

	historyText := renderPriorHistoryForPreSummary(history)
	if strings.TrimSpace(historyText) == "" {
		return priorSummary, "", false
	}

	profile := ResolveContextProfile(lr.Registry, chatModelID, p)
	strategy := profile.Strategy()
	maxChars := strategy.MaxSummaryChars
	if maxChars <= 0 || maxChars > MaxPreSummaryHistoryChars {
		maxChars = MaxPreSummaryHistoryChars
	}
	if len(historyText) > maxChars {
		historyText = historyText[len(historyText)-maxChars:]
		historyText = "...(较早的历史已截断)\n" + historyText
	}

	var b strings.Builder
	b.WriteString("当前用户问题：\n")
	b.WriteString(currentQuestion)
	b.WriteString("\n\n")
	if strings.TrimSpace(priorSummary) != "" {
		b.WriteString("已有会话摘要（供参考，保留仍相关的事实）：\n")
		b.WriteString(priorSummary)
		b.WriteString("\n\n")
	}
	b.WriteString("近期对话历史（工具结果已压缩）：\n")
	b.WriteString(historyText)

	prompt := "请根据「当前用户问题」从历史中提取对完成本任务仍然有用的上下文。" +
		"忽略闲聊与无关内容。使用简体中文。按以下小节输出（没有的小节写「无」）：\n" +
		"### Goal\n### Relevant Files\n### Decisions\n### Progress\n### Open Items\n\n" +
		b.String()

	promptJSON, _ := json.Marshal(prompt)
	summaryModel := strategy.SummarizerModelID
	if summaryModel == "" {
		summaryModel = chatModelID
	}
	summaryProvider := p
	if lr.Registry != nil && summaryModel != chatModelID {
		if sp := lr.Registry.ResolveProvider(summaryModel); sp != nil {
			summaryProvider = sp
		}
	}

	summaryReq := provider.StreamRequest{
		Model: summaryModel,
		BaseSystem: "你是精确的任务上下文提取器。只保留回答当前问题所需的技术事实——" +
			"目标、文件路径、函数名、关键决策、进度与待办。禁止复述无关闲聊。使用简体中文。",
		Messages: []provider.ModelMessage{
			{Role: "user", Content: promptJSON},
		},
		Abort: ctx,
	}

	ch, err := summaryProvider.StreamChat(ctx, summaryReq)
	if err != nil {
		slog.Warn("presummary: llm call failed", "err", err)
		return priorSummary, "", false
	}

	var summary strings.Builder
	for evt := range ch {
		switch evt.Type {
		case provider.EventTextDelta:
			summary.WriteString(evt.Text)
		case provider.EventError:
			slog.Warn("presummary: stream error", "err", evt.Error)
			return priorSummary, "", false
		}
	}
	taskCtx := capTaskContextText(summary.String())
	if taskCtx == "" {
		slog.Warn("presummary: empty summary")
		return priorSummary, "", false
	}

	// Cap the display text to MaxPreSummaryContentChars for persistence.
	displayText := taskCtx
	if len([]rune(displayText)) > MaxPreSummaryContentChars {
		displayText = string([]rune(displayText)[:MaxPreSummaryContentChars]) + "\n...(预摘要已截断)"
	}

	merged := mergeCompactionSummary(priorSummary, formatTaskContextAddendum(taskCtx))
	return merged, displayText, true
}

// renderPriorHistoryForPreSummary builds a compact text of messages before the
// current user turn. Tool results are shortened via compactToolResultForSummary.
func renderPriorHistoryForPreSummary(history []*session.MessageWithParts) string {
	lastUserIdx := findLastTextUserMessageIndex(history)
	if lastUserIdx <= 0 {
		return ""
	}
	prior := history[:lastUserIdx]
	msgs := convertMessages(prior, messageConvertOpts{})
	return renderMessagesForSummary(msgs)
}

// publishPreprocessEvent notifies the frontend about pre-summary progress.
func (lr *LoopRunner) publishPreprocessEvent(sessionID session.SessionID, phase string) {
	if lr.Bus == nil {
		return
	}
	lr.Bus.Publish("loop.preprocess", map[string]string{
		"sessionId": string(sessionID),
		"phase":     phase,
	})
}

// persistPreSummaryMessage creates a user message with a tool part so the
// pre-summary is rendered exactly like any other tool-execution message
// (using the standard ToolPartDisplay component on the frontend).
func (lr *LoopRunner) persistPreSummaryMessage(
	ctx context.Context,
	sessionID session.SessionID,
	summaryText string,
	parentID *session.MessageID,
) {
	store := lr.storeOf(ctx)
	if store == nil || summaryText == "" {
		return
	}

	msgID := session.MessageID(id.NewMessageID())
	msg := &session.MessageInfo{
		ID:        msgID,
		SessionID: sessionID,
		Role:      session.RoleAssistant,
		ParentID:  parentID,
		CreatedAt: session.Now(),
	}
	if err := store.CreateMessage(msg); err != nil {
		slog.Warn("presummary: persist tool message", "err", err)
		return
	}

	title := "任务上下文提取"
	toolData, _ := json.Marshal(session.ToolPartData{
		Tool:   "pre_summary",
		CallID: string(msgID),
		State: session.ToolState{
			Status: session.ToolCompleted,
			Title:  &title,
			Output: &summaryText,
		},
	})
	part := &session.Part{
		ID:        session.PartID(id.NewPartID()),
		MessageID: msgID,
		SessionID: sessionID,
		Type:      session.PartTool,
		Data:      toolData,
		CreatedAt: session.Now(),
		UpdatedAt: session.Now(),
	}
	if err := store.CreatePart(part); err != nil {
		slog.Warn("presummary: persist tool part", "err", err)
		return
	}

	// Notify frontend so the new message appears without a full reload.
	if lr.Bus != nil {
		lr.Bus.Publish("message.updated", msg)
	}
}
