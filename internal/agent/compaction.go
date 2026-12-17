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
	"github.com/prasenjeet-symon/minicode/internal/tool"
)

const summarySectionHeader = "## 已压缩的对话历史（AI 生成的摘要）"

const compactionNotePrefix = "[上下文已自动压缩：早期对话已省略。] "

// Compaction method labels persisted in compaction_event.reason.
const (
	compactionReasonLLM               = "soft-limit-llm"
	compactionReasonTruncate          = "soft-limit-truncate"
	compactionReasonHardTrunc         = "hard-limit-truncate"
	compactionReasonToolPrune         = "tool-pruning"
	compactionReasonToolCompress      = "tool-compression"
	compactionReasonTargetUnreachable = "hard-limit-target-unreachable"
)

// MinCompactionTokenSavings is the minimum estimated token drop to count as effective compaction.
const MinCompactionTokenSavings = 500

// MinCompactionMessageDrop is the minimum message count drop to count as effective compaction.
const MinCompactionMessageDrop = 2

// PlanContextParams inputs for model-aware, cache-friendly context planning.
type PlanContextParams struct {
	Ctx            context.Context
	Provider       provider.Provider
	ChatModelID    string
	Profile        *ModelContextProfile
	BaseSystem     string
	SessionSummary string
	Messages       []provider.ModelMessage
	Tools          []provider.ToolDefinition
	Force          bool // force compaction even below soft limit
	// SummaryCooldown is set by the loop when an LLM summary ran recently.
	// Tier 2 then defers to tool-only pruning so the threshold is not
	// summarized repeatedly in quick succession. Tier 3 (last-resort floor)
	// and manual Force are unaffected.
	SummaryCooldown bool
	// TokenScale converts estimator output to provider tokens
	// (GlobalTokenCalibrator.Scale). Zero means 1.
	TokenScale float64
	// SessionID/WorkDir locate the session store for summary item extraction
	// (side-band issue/todo/info capture). Empty disables extraction.
	SessionID session.SessionID
	WorkDir   string
}

// PlanContextResult is the planned request payload after optional compaction.
type PlanContextResult struct {
	SessionSummary string
	Messages       []provider.ModelMessage
	DidCompact     bool
	Reason         string
	TokensBefore   int
	TokensAfter    int
	Tier           int  // 0..3
	CacheReset     bool // true for Summary / Force large compaction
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
	// Per-message preview budgets: the newest exchanges use larger budgets.
	type budgets struct{ text, toolPreview int }
	perIdx := make(map[int]budgets)
	seenText, seenTool := 0, 0
	for i := len(messages) - 1; i >= 0; i-- {
		m := messages[i]
		switch {
		case m.Role == "tool":
			if seenTool < recentSummaryKeep {
				perIdx[i] = budgets{maxSummaryTextCharsRecent, maxSummaryToolPreviewRecent}
				seenTool++
			}
		case modelMessageHasText(m):
			if seenText < recentSummaryKeep {
				perIdx[i] = budgets{maxSummaryTextCharsRecent, maxSummaryToolPreview}
				seenText++
			}
		}
	}
	var history strings.Builder
	for i, m := range messages {
		b := budgets{maxSummaryTextChars, maxSummaryToolPreview}
		if v, ok := perIdx[i]; ok {
			b = v
		}
		var content string
		if m.Content != nil {
			_ = json.Unmarshal(m.Content, &content)
		}
		switch {
		case m.Role == "tool":
			fmt.Fprintf(&history, "%s\n\n", compactToolResultForSummary(m.Name, content, b.toolPreview))
		case m.ToolCalls != nil:
			fmt.Fprintf(&history, "%s\n\n", compactToolCallsForSummary(m.ToolCalls))
		case content != "":
			fmt.Fprintf(&history, "[%s]: %s\n\n", m.Role, compactTextForSummary(content, b.text))
		}
	}
	return history.String()
}

const maxSummaryTextChars = 500
const maxSummaryToolPreview = 100

// Recent exchanges get a larger preview budget so decisions, file paths and
// errors from the latest turns survive summarization; older history stays at
// the compact budget.
const recentSummaryKeep = 3
const maxSummaryTextCharsRecent = 2000
const maxSummaryToolPreviewRecent = 400

func compactTextForSummary(text string, budget int) string {
	if budget <= 0 {
		budget = maxSummaryTextChars
	}
	text = strings.TrimSpace(text)
	if len(text) <= budget {
		return text
	}
	return text[:budget] + "...(truncated)"
}

func compactToolResultForSummary(toolName, content string, previewBudget int) string {
	if previewBudget <= 0 {
		previewBudget = maxSummaryToolPreview
	}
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
	if len(preview) > previewBudget {
		preview = preview[:previewBudget] + "..."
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

type removableToolExchange struct {
	start    int
	end      int
	keepText bool
}

// pruneStaleToolExchanges removes complete, old read/search tool exchanges as
// protocol-safe units. Incomplete calls, write calls, images, and the newest N
// eligible exchanges are preserved.
func pruneStaleToolExchanges(messages []provider.ModelMessage, keepRecent int) []provider.ModelMessage {
	if len(messages) == 0 || keepRecent < 0 {
		return messages
	}
	var exchanges []removableToolExchange
	for i := 0; i < len(messages); i++ {
		m := messages[i]
		if m.Role != "assistant" || len(m.ToolCalls) == 0 {
			continue
		}
		callIDs, allReadOnly := readOnlyToolCallIDs(m.ToolCalls)
		if len(callIDs) == 0 || !allReadOnly {
			continue
		}
		matched := make(map[string]bool, len(callIDs))
		end := i + 1
		hasImages := false
		for end < len(messages) && messages[end].Role == "tool" {
			tm := messages[end]
			if len(tm.Images) > 0 {
				hasImages = true
			}
			if _, ok := callIDs[tm.ToolCallID]; ok {
				matched[tm.ToolCallID] = true
			}
			end++
		}
		if hasImages || len(matched) != len(callIDs) {
			continue
		}
		exchanges = append(exchanges, removableToolExchange{
			start:    i,
			end:      end,
			keepText: modelMessageHasText(m),
		})
		i = end - 1
	}
	removeCount := len(exchanges) - keepRecent
	if removeCount <= 0 {
		return messages
	}
	removeAt := make(map[int]removableToolExchange, removeCount)
	for _, ex := range exchanges[:removeCount] {
		removeAt[ex.start] = ex
	}
	out := make([]provider.ModelMessage, 0, len(messages)-removeCount*2)
	for i := 0; i < len(messages); {
		ex, ok := removeAt[i]
		if !ok {
			out = append(out, messages[i])
			i++
			continue
		}
		if ex.keepText {
			assistantText := messages[i]
			assistantText.ToolCalls = nil
			out = append(out, assistantText)
			// Keep assistant text only; the companion tool results are
			// already skipped by advancing i to ex.end. Their tool_calls
			// were removed so sending role=tool without matching
			// tool_calls would cause 400 errors from strict providers.
		}
		i = ex.end
	}
	return out
}

func readOnlyToolCallIDs(raw json.RawMessage) (map[string]struct{}, bool) {
	type functionCall struct {
		ID       string `json:"id"`
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
	}
	var calls []functionCall
	if err := json.Unmarshal(raw, &calls); err != nil || len(calls) == 0 {
		return nil, false
	}
	ids := make(map[string]struct{}, len(calls))
	for _, call := range calls {
		name := tool.CanonicalName(strings.TrimSpace(call.Function.Name))
		if call.ID == "" || name == "" || (!isReadTool(name) && !isOrientationTool(name)) {
			return nil, false
		}
		ids[call.ID] = struct{}{}
	}
	return ids, true
}

func modelMessageHasText(m provider.ModelMessage) bool {
	if len(m.Content) == 0 {
		return false
	}
	var text string
	if json.Unmarshal(m.Content, &text) == nil {
		return strings.TrimSpace(text) != ""
	}
	raw := strings.TrimSpace(string(m.Content))
	return raw != "" && raw != "null" && raw != `""`
}

func toolKeepWindowForContext(window int) int {
	switch {
	case window > 1_000_000:
		return 16
	case window >= 1_000_000:
		return 12
	case window >= 512_000:
		return 10
	case window >= 256_000:
		return 8
	case window >= 128_000:
		return 6
	default:
		return 4
	}
}

// pruneToolOutputsOpenCodeStyle shortens older completed tool outputs while
// keeping message structure and IDs. Protects the newest ProtectRecentUserTurns
// and PruneProtectToolTokens of tool output; only runs when reclaimable tokens
// exceed PruneMinimumReclaimTokens (OpenCode-inspired dual threshold).
func pruneToolOutputsOpenCodeStyle(messages []provider.ModelMessage, strategy CompactionStrategy) []provider.ModelMessage {
	if len(messages) == 0 {
		return messages
	}
	protectTurns := strategy.ProtectRecentUserTurns
	if protectTurns <= 0 {
		protectTurns = 2
	}
	protectTokens := strategy.PruneProtectToolTokens
	if protectTokens <= 0 {
		protectTokens = 40_000
	}
	minReclaim := strategy.PruneMinimumReclaimTokens
	if minReclaim <= 0 {
		minReclaim = 20_000
	}

	userTurns := 0
	protectFrom := 0
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == "user" && messages[i].ToolCallID == "" {
			userTurns++
			if userTurns >= protectTurns {
				protectFrom = i
				break
			}
		}
	}

	type candidate struct {
		idx    int
		tokens int
	}
	var candidates []candidate
	protectedBudget := 0
	for i := len(messages) - 1; i >= 0; i-- {
		m := messages[i]
		if m.Role != "tool" {
			continue
		}
		name := tool.CanonicalName(m.Name)
		if isOrientationTool(name) || isWriteTool(name) {
			continue
		}
		if len(m.Images) > 0 {
			continue
		}
		var content string
		if m.Content != nil {
			_ = json.Unmarshal(m.Content, &content)
		}
		if isAlreadyCompressed(content) {
			continue
		}
		tok := estimateTextTokens(content)
		if i >= protectFrom {
			protectedBudget += tok
			if protectedBudget <= protectTokens {
				continue
			}
		}
		candidates = append(candidates, candidate{idx: i, tokens: tok})
	}

	reclaimable := 0
	for _, c := range candidates {
		reclaimable += c.tokens
	}
	if reclaimable < minReclaim {
		return messages
	}

	out := make([]provider.ModelMessage, len(messages))
	copy(out, messages)
	for _, c := range candidates {
		var content string
		if out[c.idx].Content != nil {
			_ = json.Unmarshal(out[c.idx].Content, &content)
		}
		summary := summarizeStaleToolResult(out[c.idx].Name, content)
		out[c.idx].Content, _ = json.Marshal(summary)
		out[c.idx].Images = nil
	}
	return out
}

// imageProtectRecentUserTurns 发送侧图片保留的 user turn 数。1 = 图片只在
// 其所在 user turn 内带给模型，跨 turn 立即降级为文字描述（「图片只发一次」），
// 避免无状态 API 每轮全量重发历史图片、重复计视觉 token。
const imageProtectRecentUserTurns = 1

// dropStaleImages replaces historical image payloads with placeholder text.
// Images cannot be summarized — they are the single largest request payload
// and survive every text-only prune — so older turns are downgraded to a
// placeholder/description while the newest protectRecentUserTurns user turns
// keep their images untouched. Only the in-memory send payload changes: DB
// history keeps the originals (前端聊天记录照常展示原图).
//
// 发送侧在每轮请求前应用（loop.go，protect=1，图片只发一次）；tier 2/3 深压缩
// 路径不再重复调用。desc 非 nil 时优先降级为 LLM 生成的图片描述（描述未就绪
// 则本轮用占位符并调度异步生成，下轮生效），保留图内信息让模型仍能回答图片追问。
func dropStaleImages(messages []provider.ModelMessage, protectRecentUserTurns int, desc imageDescriber) []provider.ModelMessage {
	if len(messages) == 0 {
		return messages
	}
	protectTurns := protectRecentUserTurns
	if protectTurns <= 0 {
		protectTurns = 2
	}

	protectFrom := 0
	userTurns := 0
	for i := len(messages) - 1; i >= 0; i-- {
		if !isImageTurnUserMessage(messages, i) {
			continue
		}
		// 连续的用户输入消息属于同一 turn（多文件上传各自成消息 + 最终文字
		// 消息），不能各算一个 turn，否则同一轮上传的图片会在本轮被误降级。
		if i > 0 && isImageTurnUserMessage(messages, i-1) {
			continue
		}
		userTurns++
		if userTurns >= protectTurns {
			protectFrom = i
			break
		}
	}

	out := make([]provider.ModelMessage, len(messages))
	copy(out, messages)
	for i := range out {
		if i >= protectFrom {
			continue
		}
		m := &out[i]
		if len(m.Images) == 0 {
			continue
		}
		imgs := m.Images
		m.Images = nil
		var content string
		if m.Content != nil {
			_ = json.Unmarshal(m.Content, &content)
		}
		ph := placeholderForStaleImages(imgs, desc)
		if content == "" {
			content = ph
		} else {
			content = content + "\n\n" + ph
		}
		m.Content, _ = json.Marshal(content)
	}
	return out
}

// isImageTurnUserMessage 判定消息是否为发起 user turn 的用户输入（排除工具
// 结果消息）：dropStaleImages 用它从后往前数 user turn。
func isImageTurnUserMessage(messages []provider.ModelMessage, i int) bool {
	m := messages[i]
	return m.Role == "user" && m.ToolCallID == ""
}

// placeholderForStaleImages 为被降级的旧图生成替代文本：有描述用描述（保语义），
// 无描述则占位并调度异步生成（下轮生效）。
func placeholderForStaleImages(imgs []provider.MessageImage, desc imageDescriber) string {
	return placeholderForOmittedImages(imgs, desc, imageOmitLabelStale)
}

// placeholderForOmittedImages 为被降级的图片生成替代文本（label 区分「历史图片」
// 与「本 turn 已发送过」两种降级原因）：有描述用描述（保语义），无描述则占位
// 并调度异步生成（下轮生效）。
func placeholderForOmittedImages(imgs []provider.MessageImage, desc imageDescriber, label string) string {
	if desc == nil {
		return fmt.Sprintf("[%s（%d 张，如需查看请重新提供）]", label, len(imgs))
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("[%s（%d 张），内容描述：", label, len(imgs)))
	for i, img := range imgs {
		if i > 0 {
			b.WriteString("；")
		}
		if d := strings.TrimSpace(desc.Describe(img)); d != "" {
			b.WriteString(d)
		} else {
			desc.Schedule(img)
			b.WriteString("（描述生成中，如需查看请重新提供）")
		}
	}
	b.WriteString("]")
	return b.String()
}

func applySmallCompaction(messages []provider.ModelMessage, strategy CompactionStrategy, profile *ModelContextProfile) []provider.ModelMessage {
	keep := strategy.ToolKeepExchanges
	if keep <= 0 && profile != nil {
		keep = profile.ToolKeepExchanges
	}
	if keep <= 0 {
		keep = toolKeepWindowForContext(0)
		if profile != nil {
			keep = toolKeepWindowForContext(profile.ContextWindowTokens)
		}
	}
	// 1) Drop old read/search exchanges entirely (same removal shape as large compaction).
	prunedExchanges := pruneStaleToolExchanges(messages, keep)
	// 2) Older remaining tool_calls (e.g. writes) keep only compact args; recent N keep full params.
	collapsed := collapseStaleToolCallArguments(prunedExchanges, keep)
	// 3) OpenCode-style result prune + write/read result compression.
	cfg := ToolCompressionConfigForProfile(profile)
	prunedResults := pruneToolOutputsOpenCodeStyle(collapsed, strategy)
	return compressToolResultsSmart(prunedResults, cfg)
}

// collapseStaleToolCallArguments keeps full tool-call arguments for the newest
// keepRecent completed exchanges; older assistant tool_calls are rewritten to a
// compact argument form (path/query keys only; write bodies omitted).
func collapseStaleToolCallArguments(messages []provider.ModelMessage, keepRecent int) []provider.ModelMessage {
	if len(messages) == 0 || keepRecent < 0 {
		return messages
	}
	type exchange struct {
		assistantIdx int
	}
	var exchanges []exchange
	for i := 0; i < len(messages); i++ {
		m := messages[i]
		if m.Role != "assistant" || len(m.ToolCalls) == 0 {
			continue
		}
		callIDs := toolCallIDs(m.ToolCalls)
		if len(callIDs) == 0 {
			continue
		}
		matched := 0
		end := i + 1
		for end < len(messages) && messages[end].Role == "tool" {
			if _, ok := callIDs[messages[end].ToolCallID]; ok {
				matched++
			}
			end++
		}
		// Only collapse completed exchanges; incomplete chains stay untouched.
		if matched == len(callIDs) {
			exchanges = append(exchanges, exchange{assistantIdx: i})
		}
		i = end - 1
	}
	collapseCount := len(exchanges) - keepRecent
	if collapseCount <= 0 {
		return messages
	}
	collapseAt := make(map[int]bool, collapseCount)
	for _, ex := range exchanges[:collapseCount] {
		collapseAt[ex.assistantIdx] = true
	}
	out := make([]provider.ModelMessage, len(messages))
	copy(out, messages)
	for idx := range collapseAt {
		compacted, ok := compactAssistantToolCallArguments(out[idx].ToolCalls)
		if !ok {
			continue
		}
		out[idx].ToolCalls = compacted
	}
	return out
}

func toolCallIDs(raw json.RawMessage) map[string]struct{} {
	type functionCall struct {
		ID string `json:"id"`
	}
	var calls []functionCall
	if err := json.Unmarshal(raw, &calls); err != nil {
		return nil
	}
	ids := make(map[string]struct{}, len(calls))
	for _, c := range calls {
		if c.ID != "" {
			ids[c.ID] = struct{}{}
		}
	}
	return ids
}

func compactAssistantToolCallArguments(raw json.RawMessage) (json.RawMessage, bool) {
	type fn struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	}
	type call struct {
		ID       string `json:"id"`
		Type     string `json:"type"`
		Function fn     `json:"function"`
	}
	var calls []call
	if err := json.Unmarshal(raw, &calls); err != nil || len(calls) == 0 {
		return raw, false
	}
	changed := false
	for i := range calls {
		compacted := compactToolArgsJSON(calls[i].Function.Name, calls[i].Function.Arguments)
		if compacted != calls[i].Function.Arguments {
			calls[i].Function.Arguments = compacted
			changed = true
		}
	}
	if !changed {
		return raw, false
	}
	out, err := json.Marshal(calls)
	if err != nil {
		return raw, false
	}
	return out, true
}

// compactToolArgsJSON reduces tool arguments for stale calls: keep identity keys,
// replace large write bodies with size placeholders.
func compactToolArgsJSON(toolName, argsJSON string) string {
	argsJSON = strings.TrimSpace(argsJSON)
	if argsJSON == "" || argsJSON == "{}" {
		return argsJSON
	}
	var m map[string]any
	if json.Unmarshal([]byte(argsJSON), &m) != nil {
		if len(argsJSON) <= 160 {
			return argsJSON
		}
		return argsJSON[:160] + "..."
	}
	out := make(map[string]any, 8)
	keepKeys := []string{"path", "file_path", "query", "pattern", "command", "subdir", "node_id", "top_k", "offset", "limit"}
	for _, key := range keepKeys {
		if v, ok := m[key]; ok {
			s := fmt.Sprint(v)
			if len(s) > 200 {
				s = s[:200] + "..."
			}
			out[key] = s
		}
	}
	for _, key := range []string{"content", "new_string", "old_string", "new_str", "old_str"} {
		if v, ok := m[key]; ok {
			s := fmt.Sprint(v)
			out[key] = fmt.Sprintf("[omitted %d bytes]", len(s))
		}
	}
	if len(out) == 0 {
		return compactToolArgsForSummary(toolName, argsJSON)
	}
	b, err := json.Marshal(out)
	if err != nil {
		return compactToolArgsForSummary(toolName, argsJSON)
	}
	return string(b)
}

func trimOversizedSummary(sessionSummary string, softLimit int) string {
	if softLimit <= 0 || len(sessionSummary) <= MaxSessionSummaryChars/2 {
		return sessionSummary
	}
	overheadHint := estimateTextTokens(sessionSummary)
	if overheadHint <= softLimit/2 {
		return sessionSummary
	}
	if memPart, compPart := stripMemoryFromL1(sessionSummary); compPart != "" {
		trimmed := capCompactionSummaryText(compPart)
		if memPart != "" {
			return recomposeL1Summary(memPart, trimmed)
		}
		return trimmed
	}
	return sessionSummary
}

func (lr *LoopRunner) runSummaryCompaction(
	params PlanContextParams,
	strategy CompactionStrategy,
	messages []provider.ModelMessage,
	forceTarget int,
) PlanContextResult {
	tokensBefore := estimateRequestTokens(buildStreamRequestForEstimate(
		params.BaseSystem, params.SessionSummary, params.Messages, params.Tools,
	))
	result := PlanContextResult{
		SessionSummary: params.SessionSummary,
		Messages:       params.Messages,
		TokensBefore:   tokensBefore,
		TokensAfter:    tokensBefore,
		CacheReset:     true,
	}

	sessionSummary := trimOversizedSummary(params.SessionSummary, params.Profile.SoftLimitTokens)
	forceStrategy := strategy
	if forceTarget > 0 {
		overhead := estimateFixedOverhead(params.BaseSystem, sessionSummary, params.Tools)
		forceStrategy.RecentBudgetTokens = forceTarget - overhead
		if forceStrategy.RecentBudgetTokens < 1024 {
			forceStrategy.RecentBudgetTokens = 1024
		}
	}

	mergedSummary, compacted, ok, method := lr.compactMessages(
		params.Ctx,
		params.Provider,
		params.ChatModelID,
		messages,
		forceStrategy,
		sessionSummary,
		true,
		summaryItemRef{SessionID: params.SessionID, WorkDir: params.WorkDir},
	)
	if !ok {
		compacted = compactMessagesTruncate(messages, forceStrategy, true)
		method = compactionReasonHardTrunc
	}

	result.SessionSummary = mergedSummary
	result.Messages = compacted
	result.TokensAfter = estimateRequestTokens(buildStreamRequestForEstimate(
		params.BaseSystem, mergedSummary, compacted, params.Tools,
	))
	result.Reason = method
	if result.Reason == "" {
		result.Reason = compactionReasonTruncate
	}

	// BaseSystem/SessionSummary/Tools are invariant across passes (only
	// result.Messages shrinks each iteration), so compute their token cost
	// once instead of re-estimating it on every one of the up to 8 passes.
	overhead := estimateFixedOverhead(params.BaseSystem, result.SessionSummary, params.Tools)
	target := forceTarget
	if target <= 0 {
		// Tier 2 soft path: compactMessages already split the history at
		// RecentBudgetTokens. Only converge further on split-boundary slack —
		// never force down to the Tier-3 target here, which would over-compress
		// ordinary tier-2 compaction to ~20% of the window.
		target = overhead + strategy.RecentBudgetTokens
	}
	for pass := 0; pass < 8 && result.TokensAfter > target && len(result.Messages) > 2; pass++ {
		messageBudget := target - overhead
		if messageBudget < 1024 {
			messageBudget = 1024
		}
		_, next := forceSplitOldRecent(result.Messages, messageBudget)
		next = ensureStartsWithUser(next)
		if len(next) == 0 || len(next) >= len(result.Messages) {
			break
		}
		result.Messages = next
		msgTokens := 0
		for _, m := range result.Messages {
			msgTokens += estimateMessageTokens(m)
		}
		result.TokensAfter = overhead + msgTokens
		result.Reason = compactionReasonHardTrunc
	}

	if result.TokensAfter > target &&
		estimateFixedOverhead(params.BaseSystem, result.SessionSummary, params.Tools) >= target {
		result.Reason = compactionReasonTargetUnreachable
	}

	// Large summary must reduce request message count when possible.
	result.DidCompact = compactionWasEffective(
		tokensBefore, result.TokensAfter, len(params.Messages), len(result.Messages),
	) && (len(result.Messages) < len(params.Messages) || result.Reason == compactionReasonTargetUnreachable)
	if !result.DidCompact {
		result.SessionSummary = params.SessionSummary
		result.Messages = params.Messages
		result.TokensAfter = tokensBefore
		result.Reason = ""
		result.CacheReset = false
	}
	return result
}

// PlanContext compacts messages when over the model-aware token budget.
// TokenScale is the estimate→provider multiplier learned from real usage
// (GlobalTokenCalibrator). Tier thresholds are declared in provider tokens
// (derived from the real context window), so they are converted onto the
// estimator's scale before comparison; reported token counts are converted
// back to the provider scale.
func (lr *LoopRunner) PlanContext(params PlanContextParams) PlanContextResult {
	scale := params.TokenScale
	if scale <= 0 {
		scale = 1
	}
	result := lr.planContext(params, scale)
	if scale != 1 {
		result.TokensBefore = int(float64(result.TokensBefore) * scale)
		result.TokensAfter = int(float64(result.TokensAfter) * scale)
	}
	return result
}

// planContext runs the tier ladder with strategy thresholds converted to the
// estimator's token scale via scale (see PlanContext).
func (lr *LoopRunner) planContext(params PlanContextParams, scale float64) PlanContextResult {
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

	strategy := adjustCompactionStrategy(params.Profile, params.BaseSystem, params.SessionSummary, params.Tools)
	if scale != 1 {
		// provider tokens → estimator tokens for every budget/threshold that
		// is compared against estimateRequestTokens/estimateMessageTokens
		// output inside the tier ladder.
		strategy.RecentBudgetTokens = int(float64(strategy.RecentBudgetTokens) / scale)
		strategy.TierToolCompressTokens = int(float64(strategy.TierToolCompressTokens) / scale)
		strategy.TierSummaryTokens = int(float64(strategy.TierSummaryTokens) / scale)
		strategy.TierForceCompressTokens = int(float64(strategy.TierForceCompressTokens) / scale)
		strategy.ForceCompressTargetTokens = int(float64(strategy.ForceCompressTargetTokens) / scale)
	}
	tier := DetectCompactionTier(tokensBefore, strategy)
	if params.Force {
		tier = 3
	}
	result.Tier = tier

	switch tier {
	case 0:
		return result

	case 1:
		// Small compaction: structure-preserving tool output prune. No summary epoch change.
		compacted := applySmallCompaction(params.Messages, strategy, params.Profile)
		result.Messages = compacted
		result.TokensAfter = estimateRequestTokens(buildStreamRequestForEstimate(
			params.BaseSystem, params.SessionSummary, compacted, params.Tools,
		))
		// Small compaction may keep message count unchanged.
		result.DidCompact = result.TokensAfter+MinCompactionTokenSavings <= tokensBefore ||
			len(result.Messages)+MinCompactionMessageDrop <= len(params.Messages)
		if result.DidCompact {
			if len(result.Messages) < len(params.Messages) {
				result.Reason = compactionReasonToolPrune
			} else {
				result.Reason = compactionReasonToolCompress
			}
		} else {
			result.Messages = params.Messages
			result.TokensAfter = tokensBefore
		}
		return result

	case 2:
		// Summary large compaction: small prune first, then summarize/drop old turns.
		pre := applySmallCompaction(params.Messages, strategy, params.Profile)
		afterSmall := estimateRequestTokens(buildStreamRequestForEstimate(
			params.BaseSystem, params.SessionSummary, pre, params.Tools,
		))
		if afterSmall < strategy.TierSummaryTokens {
			result.Messages = pre
			result.TokensAfter = afterSmall
			result.DidCompact = afterSmall+MinCompactionTokenSavings <= tokensBefore
			if result.DidCompact {
				result.Reason = compactionReasonToolCompress
			}
			return result
		}
		if params.SummaryCooldown {
			// Cooldown: an LLM summary ran a few steps ago. Make do with
			// tool-only pruning and defer the next summary — summarizing at
			// the threshold in quick succession burns summarizer tokens and
			// discards context that was just distilled. The tier-3 force
			// floor below remains available if usage keeps climbing.
			result.Messages = pre
			result.TokensAfter = afterSmall
			result.DidCompact = afterSmall+MinCompactionTokenSavings <= tokensBefore ||
				len(result.Messages)+MinCompactionMessageDrop <= len(params.Messages)
			if result.DidCompact {
				result.Reason = compactionReasonToolCompress
			} else {
				result.Messages = params.Messages
				result.TokensAfter = tokensBefore
			}
			return result
		}
		out := lr.runSummaryCompaction(params, strategy, pre, 0)
		out.Tier = 2
		return out

	default:
		// Tier 3 / Force: same summary path, converge toward the force target.
		pre := applySmallCompaction(params.Messages, strategy, params.Profile)
		forceTarget := strategy.ForceCompressTargetTokens
		if !params.Force {
			// Auto tier 3 soft landing: if tool pruning alone already reached
			// the force target, skip the LLM summary entirely. Manual Force
			// keeps the full summary path — the user asked for a cleanup.
			afterPre := estimateRequestTokens(buildStreamRequestForEstimate(
				params.BaseSystem, params.SessionSummary, pre, params.Tools))
			if afterPre <= forceTarget {
				res := PlanContextResult{
					SessionSummary: params.SessionSummary,
					Messages:       pre,
					TokensBefore:   tokensBefore,
					TokensAfter:    afterPre,
					Tier:           3,
				}
				res.DidCompact = res.TokensAfter+MinCompactionTokenSavings <= tokensBefore ||
					len(res.Messages)+MinCompactionMessageDrop <= len(params.Messages)
				if res.DidCompact {
					res.Reason = compactionReasonToolCompress
				} else {
					res.Messages = params.Messages
					res.TokensAfter = tokensBefore
				}
				return res
			}
			if afterPre < strategy.TierForceCompressTokens {
				// Pruning dropped us back below the force line: summarize
				// without the hard convergence target (same as tier 2).
				forceTarget = 0
			}
		}
		out := lr.runSummaryCompaction(params, strategy, pre, forceTarget)
		out.Tier = 3
		return out
	}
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
	itemRef summaryItemRef,
) (string, bool) {
	if len(oldMessages) == 0 || p == nil || !strategy.UseLLMSummary {
		return existingSummary, false
	}
	memPart, compPart := stripMemoryFromL1(existingSummary)
	summaryText, err := lr.llmSummarizeMessages(ctx, p, chatModelID, oldMessages, strategy, compPart, itemRef)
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
	itemRef summaryItemRef,
) (string, error) {
	start := time.Now()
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
		"\n\n输出长度约束：合并后的摘要全文控制在 4000 字以内；" +
		"优先保留仍然有效的事实与未完成的工作，已被后续事实覆盖或不再相关的过期细节直接省略，" +
		"不要逐轮复述过程。" +
		"\n\n另外，判断是否有需要传递给下一个任务的关键信息——" +
		"包括待选方案、遗留问题、优化提示、未完成的工作等。" +
		"如果有，请额外输出一个 `## Task Context` 段落，包含这些信息。" +
		"如果没有需要传递的信息，则不输出该段落。"

	// Item extraction side band: capture unfinished work structurally so it
	// survives compaction even if the model never recorded it as an item.
	var openSnapshot map[string]struct{}
	if itemRef.SessionID != "" {
		var open []*session.OpenItem
		if st := lr.storeOf(ctx); st != nil && itemRef.WorkDir != "" {
			if items, err := st.ListOpenItems(itemRef.WorkDir, itemExtractMaxItems); err == nil {
				open = items
			}
		}
		openSnapshot = make(map[string]struct{}, len(open))
		for _, it := range open {
			openSnapshot[it.ID] = struct{}{}
		}
		summarizerPrompt += itemExtractionPromptSection(open)
	}
	summarizerPrompt += "\n\n" + historyText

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

	sumCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	summaryReq.Abort = sumCtx

	ch, err := summaryProvider.StreamChat(sumCtx, summaryReq)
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
	slog.Debug("llm summarize completed",
		"model", summaryModel, "duration", time.Since(start),
		"history_chars", len(historyText), "summary_chars", summary.Len())
	cleaned, updates := parseItemUpdates(summary.String())
	if itemRef.SessionID != "" {
		lr.applyItemUpdates(ctx, itemRef, updates, openSnapshot)
	}
	return cleaned, nil
}

func (lr *LoopRunner) compactMessages(
	ctx context.Context,
	p provider.Provider,
	chatModelID string,
	messages []provider.ModelMessage,
	strategy CompactionStrategy,
	existingSummary string,
	forceSplit bool,
	itemRef summaryItemRef,
) (mergedSummary string, compacted []provider.ModelMessage, ok bool, method string) {
	oldMessages, recent := splitMessagesByTokenBudget(messages, strategy.RecentBudgetTokens)
	// Fold whatever gets trimmed off recent's leading edge back into
	// oldMessages instead of using ensureStartsWithUser directly here: this
	// path summarizes oldMessages, so a message dropped from recent without
	// being added to oldMessages would vanish from both the summary and the
	// sent request with no trace (see splitLeadingNonUser's doc comment).
	var stripped []provider.ModelMessage
	stripped, recent = splitLeadingNonUser(recent)
	oldMessages = append(oldMessages, stripped...)
	if len(oldMessages) == 0 && forceSplit && len(messages) > 2 {
		oldMessages, recent = forceSplitOldRecent(messages, strategy.RecentBudgetTokens)
		stripped, recent = splitLeadingNonUser(recent)
		oldMessages = append(oldMessages, stripped...)
	}
	if len(recent) == 0 {
		trunc := compactMessagesTruncate(messages, strategy, true)
		return existingSummary, trunc, len(oldMessages) > 0, compactionReasonHardTrunc
	}
	if len(oldMessages) == 0 {
		return existingSummary, messages, false, ""
	}

	if merged, summarized := lr.summarizeDroppedMessages(ctx, p, chatModelID, oldMessages, strategy, existingSummary, itemRef); summarized {
		return merged, recent, true, compactionReasonLLM
	}
	if strategy.UseLLMSummary && p != nil {
		slog.Warn("llm compact: summary failed, keeping recent slice without L1 merge", "dropped", len(oldMessages))
	}

	return existingSummary, recent, true, compactionReasonTruncate
}
