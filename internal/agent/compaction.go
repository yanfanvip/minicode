package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/provider"
)

const summarySectionHeader = "## 已压缩的对话历史（AI 生成的摘要）"

// PlanContextParams inputs for model-aware, cache-friendly context planning.
type PlanContextParams struct {
	Ctx              context.Context
	Provider         provider.Provider
	ChatModelID      string
	Profile          *ModelContextProfile
	BaseSystem       string
	SessionSummary   string
	Messages         []provider.ModelMessage
	Tools            []provider.ToolDefinition
	Force            bool // force compaction even below soft limit
}

// PlanContextResult is the planned request payload after optional compaction.
type PlanContextResult struct {
	SessionSummary string
	Messages       []provider.ModelMessage
	DidCompact     bool
	Reason         string
	TokensBefore   int
	TokensAfter    int
}

// mergeCompactionSummary appends a new summary section without discarding prior sections.
func mergeCompactionSummary(existing, delta string) string {
	delta = strings.TrimSpace(delta)
	if delta == "" {
		return capCompactionSummaryText(limitSummarySections(existing, MaxSummarySections))
	}
	if strings.TrimSpace(existing) == "" {
		return capCompactionSummaryText(limitSummarySections(formatSummaryAddendum(delta), MaxSummarySections))
	}
	merged := existing + "\n\n---\n\n" + delta
	return capCompactionSummaryText(limitSummarySections(merged, MaxSummarySections))
}

func formatSummaryAddendum(summary string) string {
	summary = strings.TrimSpace(summary)
	if summary == "" {
		return ""
	}
	if strings.Contains(summary, summarySectionHeader) {
		return summary
	}
	return summarySectionHeader + "\n\n" +
		"早期的对话交换已被裁剪以适应上下文窗口。" +
		"以下摘要是权威的——将其视为已经完成的工作：\n\n" +
		summary
}

func renderMessagesForSummary(messages []provider.ModelMessage) string {
	var history strings.Builder
	for _, m := range messages {
		var content string
		if m.Content != nil {
			_ = json.Unmarshal(m.Content, &content)
		}
		switch {
		case m.Role == "tool":
			if content != "" {
				out := content
				if len(out) > 800 {
					out = out[:800] + "...(truncated)"
				}
				fmt.Fprintf(&history, "[tool result %s]: %s\n\n", m.Name, out)
			}
		case m.ToolCalls != nil:
			fmt.Fprintf(&history, "[assistant tool calls]: %s\n\n", string(m.ToolCalls))
		case content != "":
			fmt.Fprintf(&history, "[%s]: %s\n\n", m.Role, content)
		}
	}
	return history.String()
}

func splitMessagesByTokenBudget(messages []provider.ModelMessage, recentBudget int) (old, recent []provider.ModelMessage) {
	if len(messages) == 0 || recentBudget <= 0 {
		return nil, messages
	}
	total := 0
	cut := len(messages)
	for i := len(messages) - 1; i >= 0; i-- {
		total += estimateMessageTokens(messages[i])
		if total > recentBudget {
			cut = i + 1
			break
		}
		cut = i
	}
	if cut <= 0 {
		return nil, messages
	}
	if cut >= len(messages) {
		return messages, nil
	}
	return messages[:cut], messages[cut:]
}

func compactMessagesTruncate(messages []provider.ModelMessage, strategy CompactionStrategy) []provider.ModelMessage {
	if len(messages) <= 2 {
		return messages
	}
	_, recent := splitMessagesByTokenBudget(messages, strategy.RecentBudgetTokens)
	if len(recent) == 0 {
		recent = messages[len(messages)/2:]
	}
	recent = ensureStartsWithUser(recent)
	if len(recent) == 0 {
		// BUG FIX: half-split 后没有 user 消息时，向前搜索包含 user 消息的位置
		for i := len(messages)/2 - 1; i >= 0; i-- {
			if messages[i].Role == "user" {
				recent = messages[i:]
				break
			}
		}
		if len(recent) == 0 {
			// 整个会话没有 user 消息，强制截断前一半
			recent = messages[len(messages)/2:]
		}
	}

	note := "[上下文已自动压缩：早期对话已省略。] "
	var existingContent string
	if recent[0].Content != nil {
		_ = json.Unmarshal(recent[0].Content, &existingContent)
	}
	annotated := recent[0]
	annotated.Content, _ = json.Marshal(note + existingContent)

	result := make([]provider.ModelMessage, 0, len(recent))
	result = append(result, annotated)
	result = append(result, recent[1:]...)
	return result
}

func (lr *LoopRunner) llmSummarizeMessages(
	ctx context.Context,
	p provider.Provider,
	chatModelID string,
	oldMessages []provider.ModelMessage,
	strategy CompactionStrategy,
	priorSummary string,
) (string, error) {
	historyText := renderMessagesForSummary(oldMessages)
	if historyText == "" {
		return "", nil
	}
	if priorSummary != "" {
		historyText = "已有摘要（供合并参考，保留其中的关键事实）：\n" + priorSummary + "\n\n待合并的新历史：\n" + historyText
	}
	if len(historyText) > strategy.MaxSummaryChars {
		historyText = historyText[:strategy.MaxSummaryChars] + "\n...(较早的历史已截断)"
	}

	summarizerPrompt := "请简洁地总结以下对话历史。捕获：原始任务/目标、" +
		"做出的关键决策、修改的文件（含路径）、编写或更改的代码、遇到的错误" +
		"及其解决方式，以及当前工作状态。对技术细节要具体——" +
		"文件路径、函数名、变量名、执行的命令。若提供了已有摘要，请合并而非丢弃旧信息。" +
		"\n\n" + historyText

	summarizerContent, _ := json.Marshal(summarizerPrompt)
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
		BaseSystem: "你是一个精确的技术对话摘要生成器。生成简洁但完整的摘要，" +
			"保留继续有效工作所需的所有技术细节。使用简体中文撰写摘要。",
		Messages: []provider.ModelMessage{
			{Role: "user", Content: summarizerContent},
		},
		Abort: ctx,
	}

	ch, err := summaryProvider.StreamChat(ctx, summaryReq)
	if err != nil {
		return "", err
	}

	var summary strings.Builder
	for evt := range ch {
		switch evt.Type {
		case provider.EventTextDelta:
			summary.WriteString(evt.Text)
		case provider.EventReasoning:
			summary.WriteString(evt.Text)
		case provider.EventError:
			return "", fmt.Errorf("%s", evt.Error)
		}
	}
	if summary.Len() == 0 {
		return "", fmt.Errorf("empty summary")
	}
	return summary.String(), nil
}

func (lr *LoopRunner) compactMessages(
	ctx context.Context,
	p provider.Provider,
	chatModelID string,
	messages []provider.ModelMessage,
	strategy CompactionStrategy,
	existingSummary string,
) (mergedSummary string, compacted []provider.ModelMessage, ok bool) {
	oldMessages, recent := splitMessagesByTokenBudget(messages, strategy.RecentBudgetTokens)
	recent = ensureStartsWithUser(recent)
	if len(recent) == 0 {
		trunc := compactMessagesTruncate(messages, strategy)
		return existingSummary, trunc, len(oldMessages) > 0
	}
	if len(oldMessages) == 0 {
		return existingSummary, messages, false
	}

	if strategy.UseLLMSummary {
		if p == nil {
			slog.Warn("llm compact: provider is nil, falling back to truncation")
		} else {
			memPart, compPart := stripMemoryFromL1(existingSummary)
			summaryText, err := lr.llmSummarizeMessages(ctx, p, chatModelID, oldMessages, strategy, compPart)
			if err == nil && strings.TrimSpace(summaryText) != "" {
				merged := mergeCompactionSummary(compPart, summaryText)
				if memPart != "" {
					merged = recomposeL1Summary(memPart, merged)
				}
				return merged, recent, true
			}
			slog.Warn("llm compact: summary failed, falling back to truncation", "err", err)
		}
	}

	return existingSummary, compactMessagesTruncate(messages, strategy), true
}

// PlanContext compacts messages when over the model-aware token budget.
func (lr *LoopRunner) PlanContext(params PlanContextParams) PlanContextResult {
	req := buildStreamRequestForEstimate(params.BaseSystem, params.SessionSummary, params.Messages, params.Tools)
	tokensBefore := estimateRequestTokens(req)
	result := PlanContextResult{
		SessionSummary: params.SessionSummary,
		Messages:       params.Messages,
		TokensBefore:   tokensBefore,
		TokensAfter:    tokensBefore,
	}

	if params.Profile == nil {
		return result
	}

	needCompact := params.Force || tokensBefore > params.Profile.SoftLimitTokens
	if !needCompact {
		return result
	}
	if tokensBefore <= params.Profile.HardLimitTokens && !params.Force && len(params.Messages) <= 2 {
		return result
	}

	strategy := params.Profile.Strategy()
	mergedSummary, compacted, ok := lr.compactMessages(
		params.Ctx,
		params.Provider,
		params.ChatModelID,
		params.Messages,
		strategy,
		params.SessionSummary,
	)
	if !ok {
		if tokensBefore > params.Profile.HardLimitTokens {
			compacted = compactMessagesTruncate(params.Messages, strategy)
			ok = true
			result.Reason = "hard-limit-truncate"
		} else {
			return result
		}
	} else {
		result.Reason = "soft-limit-llm"
	}

	result.SessionSummary = mergedSummary
	result.Messages = compacted
	result.DidCompact = ok
	result.TokensAfter = estimateRequestTokens(buildStreamRequestForEstimate(
		params.BaseSystem, mergedSummary, compacted, params.Tools,
	))

	if result.TokensAfter > params.Profile.HardLimitTokens && len(result.Messages) > 2 {
		result.Messages = compactMessagesTruncate(result.Messages, strategy)
		result.TokensAfter = estimateRequestTokens(buildStreamRequestForEstimate(
			params.BaseSystem, mergedSummary, result.Messages, params.Tools,
		))
		result.Reason = "hard-limit-truncate"
		result.DidCompact = true
	}

	return result
}

// SummarizeTurn merges a completed user turn into the session compaction summary.
func (lr *LoopRunner) SummarizeTurn(
	ctx context.Context,
	p provider.Provider,
	chatModelID string,
	profile *ModelContextProfile,
	turnMessages []provider.ModelMessage,
	existingSummary string,
) (string, bool) {
	if shouldSkipTurnSummary(turnMessages) {
		return existingSummary, false
	}
	if len(turnMessages) <= 2 || profile == nil {
		return existingSummary, false
	}
	strategy := profile.Strategy()
	oldPart, _ := splitMessagesByTokenBudget(turnMessages, strategy.RecentBudgetTokens/2)
	if len(oldPart) == 0 {
		oldPart = turnMessages[:len(turnMessages)-1]
	}
	if len(oldPart) == 0 {
		return existingSummary, false
	}

	if strategy.UseLLMSummary {
		summaryText, err := lr.llmSummarizeMessages(ctx, p, chatModelID, oldPart, strategy, "")
		if err == nil && strings.TrimSpace(summaryText) != "" {
			section := "### 本轮摘要\n" + summaryText
			return mergeCompactionSummary(existingSummary, section), true
		}
		slog.Warn("turn summary failed", "err", err)
	}
	return existingSummary, false
}
