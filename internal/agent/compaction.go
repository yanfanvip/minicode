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

const compactionNotePrefix = "[上下文已自动压缩：早期对话已省略。] "

// Compaction method labels persisted in compaction_event.reason.
const (
	compactionReasonLLM       = "soft-limit-llm"
	compactionReasonTruncate  = "soft-limit-truncate"
	compactionReasonHardTrunc = "hard-limit-truncate"
)

// MinCompactionTokenSavings is the minimum estimated token drop to count as effective compaction.
const MinCompactionTokenSavings = 500

// MinCompactionMessageDrop is the minimum message count drop to count as effective compaction.
const MinCompactionMessageDrop = 2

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
			fmt.Fprintf(&history, "%s\n\n", compactToolResultForSummary(m.Name, content))
		case m.ToolCalls != nil:
			fmt.Fprintf(&history, "%s\n\n", compactToolCallsForSummary(m.ToolCalls))
		case content != "":
			fmt.Fprintf(&history, "[%s]: %s\n\n", m.Role, compactTextForSummary(content))
		}
	}
	return history.String()
}

const maxSummaryTextChars = 500
const maxSummaryToolPreview = 100

func compactTextForSummary(text string) string {
	text = strings.TrimSpace(text)
	if len(text) <= maxSummaryTextChars {
		return text
	}
	return text[:maxSummaryTextChars] + "...(truncated)"
}

func compactToolResultForSummary(toolName, content string) string {
	name := strings.TrimSpace(toolName)
	if name == "" {
		name = "tool"
	}
	content = strings.TrimSpace(content)
	if content == "" {
		return fmt.Sprintf("[tool result %s]: (empty)", name)
	}
	if strings.HasPrefix(content, "Error:") {
		errLine := content
		if len(errLine) > 200 {
			errLine = errLine[:200] + "..."
		}
		return fmt.Sprintf("[tool result %s]: error — %s", name, errLine)
	}
	if strings.Contains(content, "已省略") || strings.Contains(content, "truncated") {
		if len(content) > 180 {
			content = content[:180] + "..."
		}
		return fmt.Sprintf("[tool result %s]: %s", name, content)
	}
	lines := strings.Split(content, "\n")
	preview := strings.TrimSpace(lines[0])
	if preview == "" && len(lines) > 1 {
		preview = strings.TrimSpace(lines[1])
	}
	if len(preview) > maxSummaryToolPreview {
		preview = preview[:maxSummaryToolPreview] + "..."
	}
	return fmt.Sprintf("[tool result %s]: ok (%d bytes) %s", name, len(content), preview)
}

func compactToolCallsForSummary(toolCalls json.RawMessage) string {
	type fn struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	}
	type call struct {
		Function fn `json:"function"`
	}
	var calls []call
	if err := json.Unmarshal(toolCalls, &calls); err != nil || len(calls) == 0 {
		raw := string(toolCalls)
		if len(raw) > 200 {
			raw = raw[:200] + "..."
		}
		return "[tool calls]: " + raw
	}
	var b strings.Builder
	for i, c := range calls {
		if i > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "[tool call %s] %s", c.Function.Name, compactToolArgsForSummary(c.Function.Name, c.Function.Arguments))
	}
	return b.String()
}

func compactToolArgsForSummary(toolName, argsJSON string) string {
	argsJSON = strings.TrimSpace(argsJSON)
	if argsJSON == "" || argsJSON == "{}" {
		return "(no args)"
	}
	var m map[string]any
	if json.Unmarshal([]byte(argsJSON), &m) == nil {
		for _, key := range []string{"path", "query", "pattern", "command", "file_path", "subdir", "node_id", "top_k"} {
			if v, ok := m[key]; ok {
				s := fmt.Sprintf("%s=%v", key, v)
				if len(s) > 120 {
					s = s[:120] + "..."
				}
				return s
			}
		}
	}
	if len(argsJSON) <= 120 {
		return argsJSON
	}
	return argsJSON[:120] + "..."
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
	cut = normalizeSplitCut(messages, cut)
	if cut <= 0 {
		return nil, messages
	}
	if cut >= len(messages) {
		return messages, nil
	}
	return messages[:cut], messages[cut:]
}

// normalizeSplitCut moves the cut point backward so recent does not start mid tool-chain.
func normalizeSplitCut(messages []provider.ModelMessage, cut int) int {
	for cut > 0 && cut < len(messages) && messages[cut].Role == "tool" {
		cut--
	}
	if cut > 0 && cut < len(messages) && messages[cut].Role == "assistant" && len(messages[cut].ToolCalls) > 0 {
		return cut
	}
	// Walk back through trailing tool results, but stop at the assistant that owns them.
	for cut > 0 && messages[cut-1].Role == "tool" {
		cut--
	}
	if cut > 0 && cut < len(messages) && messages[cut].Role == "assistant" && len(messages[cut].ToolCalls) > 0 {
		return cut
	}
	return cut
}

// forceSplitOldRecent drops the oldest portion when all messages fit the recent budget
// but the overall request (L0+L1+tools+messages) still exceeds the soft limit.
func forceSplitOldRecent(messages []provider.ModelMessage, recentBudget int) (old, recent []provider.ModelMessage) {
	old, recent = splitMessagesByTokenBudget(messages, recentBudget)
	if len(old) > 0 {
		return old, recent
	}
	if len(messages) <= 2 {
		return nil, messages
	}
	cut := len(messages) / 3
	if cut < MinCompactionMessageDrop {
		cut = MinCompactionMessageDrop
	}
	if cut >= len(messages) {
		cut = len(messages) - 1
	}
	return messages[:cut], messages[cut:]
}

func compactionWasEffective(before, after int, msgsBefore, msgsAfter int) bool {
	if msgsAfter+MinCompactionMessageDrop <= msgsBefore {
		return true
	}
	return before-after >= MinCompactionTokenSavings
}

func compactMessagesTruncate(messages []provider.ModelMessage, strategy CompactionStrategy, annotate bool) []provider.ModelMessage {
	if len(messages) <= 2 {
		return messages
	}
	_, recent := splitMessagesByTokenBudget(messages, strategy.RecentBudgetTokens)
	if len(recent) == 0 {
		recent = messages[len(messages)/2:]
	}
	recent = ensureStartsWithUser(recent)
	if len(recent) == 0 {
		for i := len(messages)/2 - 1; i >= 0; i-- {
			if messages[i].Role == "user" {
				recent = messages[i:]
				break
			}
		}
		if len(recent) == 0 {
			recent = messages[len(messages)/2:]
		}
	}

	if !annotate {
		return recent
	}

	var existingContent string
	if recent[0].Content != nil {
		_ = json.Unmarshal(recent[0].Content, &existingContent)
	}
	if strings.HasPrefix(existingContent, compactionNotePrefix) {
		return recent
	}

	annotated := recent[0]
	annotated.Content, _ = json.Marshal(compactionNotePrefix + existingContent)
	result := make([]provider.ModelMessage, 0, len(recent))
	result = append(result, annotated)
	result = append(result, recent[1:]...)
	return result
}

func (lr *LoopRunner) summarizeDroppedMessages(
	ctx context.Context,
	p provider.Provider,
	chatModelID string,
	oldMessages []provider.ModelMessage,
	strategy CompactionStrategy,
	existingSummary string,
) (string, bool) {
	if len(oldMessages) == 0 || p == nil || !strategy.UseLLMSummary {
		return existingSummary, false
	}
	memPart, compPart := stripMemoryFromL1(existingSummary)
	summaryText, err := lr.llmSummarizeMessages(ctx, p, chatModelID, oldMessages, strategy, compPart)
	if err != nil || strings.TrimSpace(summaryText) == "" {
		return existingSummary, false
	}
	merged := mergeCompactionSummary(compPart, summaryText)
	if memPart != "" {
		merged = recomposeL1Summary(memPart, merged)
	}
	return merged, true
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
	forceSplit bool,
) (mergedSummary string, compacted []provider.ModelMessage, ok bool, method string) {
	oldMessages, recent := splitMessagesByTokenBudget(messages, strategy.RecentBudgetTokens)
	recent = ensureStartsWithUser(recent)
	if len(oldMessages) == 0 && forceSplit && len(messages) > 2 {
		oldMessages, recent = forceSplitOldRecent(messages, strategy.RecentBudgetTokens)
		recent = ensureStartsWithUser(recent)
	}
	if len(recent) == 0 {
		trunc := compactMessagesTruncate(messages, strategy, true)
		return existingSummary, trunc, len(oldMessages) > 0, compactionReasonHardTrunc
	}
	if len(oldMessages) == 0 {
		return existingSummary, messages, false, ""
	}

	if merged, summarized := lr.summarizeDroppedMessages(ctx, p, chatModelID, oldMessages, strategy, existingSummary); summarized {
		return merged, recent, true, compactionReasonLLM
	}
	if strategy.UseLLMSummary && p != nil {
		slog.Warn("llm compact: summary failed, keeping recent slice without L1 merge", "dropped", len(oldMessages))
	}

	return existingSummary, recent, true, compactionReasonTruncate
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

	// Pre-compress stale tool results early so the trigger decision uses the
	// actual token count the model will see, not the uncompressed original.
	preCompressed := compressToolResultsSmart(params.Messages, MemoryToolCompressionConfig())

	tokensAfterPreCompress := estimateRequestTokens(buildStreamRequestForEstimate(
		params.BaseSystem, params.SessionSummary, preCompressed, params.Tools,
	))

	strategy := adjustCompactionStrategy(params.Profile, params.BaseSystem, params.SessionSummary, params.Tools)

	// ── Force compaction bypasses tier system ────────────────────────────────
	if params.Force {
		// Use the old soft/hard limit logic for forced compaction
		needCompact := true
		if tokensAfterPreCompress <= strategy.RecentBudgetTokens && len(params.Messages) <= 2 {
			result.Messages = preCompressed
			result.TokensAfter = tokensAfterPreCompress
			return result
		}

		sessionSummary := params.SessionSummary
		overhead := estimateFixedOverhead(params.BaseSystem, sessionSummary, params.Tools)
		if overhead > params.Profile.SoftLimitTokens/2 && len(sessionSummary) > MaxSessionSummaryChars/2 {
			if memPart, compPart := stripMemoryFromL1(sessionSummary); compPart != "" {
				trimmed := capCompactionSummaryText(compPart)
				if memPart != "" {
					sessionSummary = recomposeL1Summary(memPart, trimmed)
				} else {
					sessionSummary = trimmed
				}
			}
		}

		mergedSummary, compacted, ok, method := lr.compactMessages(
			params.Ctx,
			params.Provider,
			params.ChatModelID,
			preCompressed,
			strategy,
			sessionSummary,
			needCompact,
		)
		if !ok {
			compacted = compactMessagesTruncate(preCompressed, strategy, true)
			method = compactionReasonHardTrunc
		}

		result.SessionSummary = mergedSummary
		result.Messages = compacted
		result.TokensAfter = estimateRequestTokens(buildStreamRequestForEstimate(
			params.BaseSystem, mergedSummary, compacted, params.Tools,
		))

		result.DidCompact = compactionWasEffective(
			tokensAfterPreCompress, result.TokensAfter, len(params.Messages), len(result.Messages),
		)
		if !result.DidCompact {
			result.SessionSummary = params.SessionSummary
			result.Messages = preCompressed
			result.TokensAfter = tokensAfterPreCompress
			result.Reason = ""
		} else {
			result.Reason = method
			if result.Reason == "" {
				result.Reason = compactionReasonTruncate
			}
			if len(result.Messages) == len(params.Messages) {
				result.Reason = "tool-compression"
			}
		}
		return result
	}

	// ── Tiered compression logic ────────────────────────────────────────────
	// Use adjusted tier thresholds (overhead already subtracted) so comparison
	// is against message-only token count.
	tierTool := strategy.TierToolCompressTokens
	tierSummary := strategy.TierSummaryTokens
	tierForce := strategy.TierForceCompressTokens
	forceTarget := strategy.ForceCompressTargetTokens

	switch {
	case tokensAfterPreCompress <= tierTool:
		// ── Below 300K: do nothing ──────────────────────────────────────────
		result.Messages = preCompressed
		result.TokensAfter = tokensAfterPreCompress
		return result

	case tokensAfterPreCompress <= tierSummary:
		// ── 300K~500K: tool compression only (already done above) ───────────
		result.Messages = preCompressed
		result.TokensAfter = tokensAfterPreCompress
		return result

	case tokensAfterPreCompress <= tierForce:
		// ── 500K~700K: tool compression + LLM summary + history truncation ──
		// Same as the original soft-limit path: summarize dropped messages,
		// fall back to truncation if LLM summary fails.
		sessionSummary := params.SessionSummary
		overhead := estimateFixedOverhead(params.BaseSystem, sessionSummary, params.Tools)
		if overhead > params.Profile.SoftLimitTokens/2 && len(sessionSummary) > MaxSessionSummaryChars/2 {
			if memPart, compPart := stripMemoryFromL1(sessionSummary); compPart != "" {
				trimmed := capCompactionSummaryText(compPart)
				if memPart != "" {
					sessionSummary = recomposeL1Summary(memPart, trimmed)
				} else {
					sessionSummary = trimmed
				}
			}
		}

		mergedSummary, compacted, ok, method := lr.compactMessages(
			params.Ctx,
			params.Provider,
			params.ChatModelID,
			preCompressed,
			strategy,
			sessionSummary,
			true,
		)
		if !ok {
			compacted = compactMessagesTruncate(preCompressed, strategy, true)
			method = compactionReasonHardTrunc
		}

		result.SessionSummary = mergedSummary
		result.Messages = compacted
		result.TokensAfter = estimateRequestTokens(buildStreamRequestForEstimate(
			params.BaseSystem, mergedSummary, compacted, params.Tools,
		))

		// Secondary truncation if still over hard limit
		if result.TokensAfter > params.Profile.HardLimitTokens && len(result.Messages) > 2 {
			result.Messages = compactMessagesTruncate(result.Messages, strategy, true)
			result.TokensAfter = estimateRequestTokens(buildStreamRequestForEstimate(
				params.BaseSystem, mergedSummary, result.Messages, params.Tools,
			))
			method = compactionReasonHardTrunc
		}

		result.DidCompact = compactionWasEffective(
			tokensAfterPreCompress, result.TokensAfter, len(params.Messages), len(result.Messages),
		)
		if !result.DidCompact {
			result.SessionSummary = params.SessionSummary
			result.Messages = preCompressed
			result.TokensAfter = tokensAfterPreCompress
			result.Reason = ""
		} else {
			result.Reason = method
			if result.Reason == "" {
				result.Reason = compactionReasonTruncate
			}
			if len(result.Messages) == len(params.Messages) {
				result.Reason = "tool-compression"
			}
		}
		return result

	default:
		// ── >700K: force compress to ~200K ──────────────────────────────────
		// Aggressively truncate messages to reach the target, then summarize.
		forceStrategy := strategy
		forceStrategy.RecentBudgetTokens = forceTarget
		if forceStrategy.RecentBudgetTokens < 1024 {
			forceStrategy.RecentBudgetTokens = 1024
		}

		// First pass: aggressive truncation
		old, recent := forceSplitOldRecent(preCompressed, forceStrategy.RecentBudgetTokens)
		recent = ensureStartsWithUser(recent)
		if len(recent) == 0 {
			recent = compactMessagesTruncate(preCompressed, forceStrategy, true)
		}

		// Try LLM summary for the dropped messages
		sessionSummary := params.SessionSummary
		if len(old) > 0 {
			if merged, okSum := lr.summarizeDroppedMessages(
				params.Ctx, params.Provider, params.ChatModelID, old, forceStrategy, sessionSummary,
			); okSum {
				sessionSummary = merged
			}
		}

		result.SessionSummary = sessionSummary
		result.Messages = recent
		result.TokensAfter = estimateRequestTokens(buildStreamRequestForEstimate(
			params.BaseSystem, sessionSummary, recent, params.Tools,
		))
		result.DidCompact = true
		if sessionSummary != params.SessionSummary {
			result.Reason = compactionReasonLLM
		} else {
			result.Reason = compactionReasonHardTrunc
		}

		// If still over force target, do a second truncation pass
		if result.TokensAfter > forceTarget+100000 && len(result.Messages) > 2 {
			_, secondRecent := forceSplitOldRecent(result.Messages, forceStrategy.RecentBudgetTokens/2)
			secondRecent = ensureStartsWithUser(secondRecent)
			if len(secondRecent) > 0 {
				result.Messages = secondRecent
				result.TokensAfter = estimateRequestTokens(buildStreamRequestForEstimate(
					params.BaseSystem, sessionSummary, secondRecent, params.Tools,
				))
			}
		}
		return result
	}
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
