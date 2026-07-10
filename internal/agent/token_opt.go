package agent

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/provider"
	"github.com/prasenjeet-symon/minicode/internal/session"
	"github.com/prasenjeet-symon/minicode/internal/tool"
)

const (
	// MaxSessionSummaryChars caps L1 compaction summary size sent each request.
	MaxSessionSummaryChars = 20000
	// MaxSummarySections limits rolling L1 sections before oldest are dropped.
	MaxSummarySections = 6
	// TurnSummaryBatchTurns batches turn-end summaries to reduce L1 churn.
	TurnSummaryBatchTurns = 2
	// ToolResultWindowKeep is how many recent tool results stay at full size per turn.
	ToolResultWindowKeep = 3
	// ToolResultWindowKeepMemory keeps more tool results in memory mode within a turn.
	ToolResultWindowKeepMemory = 8
	// orientationToolNames are never compressed within a turn (KV/token friendly).
	// MaxBreakdownDraftChars limits plan draft text in breakdown user prompt.
	MaxBreakdownDraftChars = 24000
	// TurnSummarySkipTokenThreshold skips LLM turn summary below this estimate.
	TurnSummarySkipTokenThreshold = 1500
	// MemoryWriteBatchSize batches memory writes across turns.
	MemoryWriteBatchSize = 3
)

// messageConvertOpts controls convertMessages behavior for KV and token savings.
type messageConvertOpts struct {
	injectDate     bool
	toolWindowKeep int
}

func convertOptsForTurn(all []*session.MessageWithParts, turnStartIdx int) messageConvertOpts {
	return messageConvertOpts{
		injectDate:     shouldInjectSessionDate(all, turnStartIdx),
		toolWindowKeep: ToolResultWindowKeep,
	}
}

func convertOptsForMemoryTurn(all []*session.MessageWithParts, turnStartIdx int) messageConvertOpts {
	return messageConvertOpts{
		injectDate:     shouldInjectSessionDate(all, turnStartIdx),
		toolWindowKeep: ToolResultWindowKeepMemory,
	}
}

func formatMemorySessionSummary(memoryText string) string {
	memoryText = strings.TrimSpace(memoryText)
	if memoryText == "" {
		return ""
	}
	return memoryL1Header + "\n\n" + memoryText
}

const memoryL1Header = "## Agentic Memory Context"

// stripMemoryFromL1 splits composed L1 into memory (static per loop) and compaction parts.
func stripMemoryFromL1(l1 string) (memoryPart, compactionPart string) {
	l1 = strings.TrimSpace(l1)
	if l1 == "" {
		return "", ""
	}
	if !strings.HasPrefix(l1, memoryL1Header) {
		return "", l1
	}
	rest := strings.TrimSpace(l1[len(memoryL1Header):])
	rest = strings.TrimPrefix(rest, "\n\n")
	if rest == "" {
		return l1, ""
	}
	sections := strings.SplitN(rest, "\n\n---\n\n", 2)
	if len(sections) == 1 {
		return memoryL1Header + "\n\n" + strings.TrimSpace(sections[0]), ""
	}
	memBody := strings.TrimSpace(sections[0])
	memBlock := memoryL1Header + "\n\n" + memBody
	return memBlock, strings.TrimSpace(sections[1])
}

// composeL1Summary merges memory context and compaction summary into L1 payload.
func composeL1Summary(memoryText, compactionSummary string) string {
	return recomposeL1Summary(formatMemorySessionSummary(memoryText), strings.TrimSpace(compactionSummary))
}

func recomposeL1Summary(memoryPart, compactionPart string) string {
	memoryPart = strings.TrimSpace(memoryPart)
	compactionPart = strings.TrimSpace(compactionPart)
	if memoryPart == "" {
		return capCompactionSummaryText(compactionPart)
	}
	if compactionPart == "" {
		return memoryPart
	}
	return capCompactionSummaryText(memoryPart + "\n\n---\n\n" + compactionPart)
}

// limitSummarySections keeps the header and most recent sections to reduce L1 growth churn.
func limitSummarySections(summary string, maxSections int) string {
	summary = strings.TrimSpace(summary)
	if summary == "" || maxSections <= 1 {
		return summary
	}
	sections := strings.Split(summary, "\n\n---\n\n")
	if len(sections) <= maxSections {
		return summary
	}
	kept := make([]string, 0, maxSections)
	kept = append(kept, sections[0])
	kept = append(kept, sections[len(sections)-(maxSections-1):]...)
	merged := strings.Join(kept, "\n\n---\n\n")
	if len(merged) > MaxSessionSummaryChars {
		return capCompactionSummaryText(merged)
	}
	return merged
}

func shouldInjectSessionDate(messages []*session.MessageWithParts, turnStartIdx int) bool {
	if turnStartIdx > 0 {
		return false
	}
	for i := 0; i < len(messages); i++ {
		if messages[i].Info.Role != session.RoleUser {
			continue
		}
		for _, p := range messages[i].Parts {
			if p.Type != session.PartText {
				continue
			}
			var data session.TextPartData
			if json.Unmarshal(p.Data, &data) == nil && strings.TrimSpace(data.Text) != "" {
				return i == turnStartIdx
			}
		}
	}
	return true
}

func compressStaleToolResults(msgs []provider.ModelMessage, keepFull int) []provider.ModelMessage {
	if keepFull <= 0 || len(msgs) == 0 {
		return msgs
	}
	var toolIdxs []int
	for i, m := range msgs {
		if m.Role == "tool" {
			toolIdxs = append(toolIdxs, i)
		}
	}
	var compressible []int
	for _, idx := range toolIdxs {
		if isOrientationTool(tool.CanonicalName(msgs[idx].Name)) {
			continue
		}
		compressible = append(compressible, idx)
	}
	if len(compressible) <= keepFull {
		return msgs
	}
	truncate := len(compressible) - keepFull
	truncateSet := make(map[int]bool, truncate)
	for _, idx := range compressible[:truncate] {
		truncateSet[idx] = true
	}
	out := make([]provider.ModelMessage, len(msgs))
	copy(out, msgs)
	for i := range out {
		if !truncateSet[i] {
			continue
		}
		var content string
		if out[i].Content != nil {
			_ = json.Unmarshal(out[i].Content, &content)
		}
		summary := summarizeStaleToolResult(out[i].Name, content)
		out[i].Content, _ = json.Marshal(summary)
		out[i].Images = nil
	}
	return out
}

func isOrientationTool(name string) bool {
	switch name {
	case "project_overview", "doc_search", "doc_retrieve", "save_insight", "codebase_map", "callgraph", "memory_recall":
		return true
	default:
		return false
	}
}

func summarizeStaleToolResult(toolName, content string) string {
	name := tool.CanonicalName(toolName)
	lines := strings.Split(content, "\n")
	preview := strings.TrimSpace(lines[0])
	if len(preview) > 100 {
		preview = preview[:100] + "..."
	}
	switch name {
	case "read":
		return fmt.Sprintf("[较早的 read 结果已省略 — 共 %d 行，首行: %s。如需再次查看请重新 read]", len(lines), preview)
	case "grep":
		return fmt.Sprintf("[较早的 grep 结果已省略 — 约 %d 条匹配。如需再次搜索请重新 grep]", countNonEmptyLines(lines))
	case "glob":
		return fmt.Sprintf("[较早的 glob 结果已省略 — %d 个路径。如需列表请重新 glob]", countNonEmptyLines(lines))
	case "bash":
		return fmt.Sprintf("[较早的 bash 输出已省略 — %d 字节。如需输出请重新运行]", len(content))
	case "codebase_map":
		return fmt.Sprintf("[较早的 codebase_map 结果已省略 — %d 字节]", len(content))
	case "doc_retrieve":
		return fmt.Sprintf("[较早的 doc_retrieve 结果已省略 — %d 字节]", len(content))
	case "doc_search":
		return fmt.Sprintf("[较早的 doc_search 结果已省略 — %d 字节]", len(content))
	default:
		return fmt.Sprintf("[较早的 %s 结果已省略 — %d 字节]", name, len(content))
	}
}

func countNonEmptyLines(lines []string) int {
	n := 0
	for _, l := range lines {
		if strings.TrimSpace(l) != "" {
			n++
		}
	}
	return n
}

func shouldSkipTurnSummary(turnMessages []provider.ModelMessage) bool {
	if len(turnMessages) <= 3 {
		return true
	}
	tokens := 0
	for _, m := range turnMessages {
		tokens += estimateMessageTokens(m)
	}
	return tokens < TurnSummarySkipTokenThreshold
}

var agentExcludedTools = map[string][]string{
	"build":     {"read_plan", "edit_plan", "submit_plan"},
	"chat":      {"write", "edit"},
	"breakdown": {"web_search"},
	"note":      {"write", "edit"},
	"index":     {"write", "edit", "web_search"},
}

var compactToolDescriptions = map[string]string{
	"bash":         "运行 shell 命令",
	"read":         "读取文件（offset/limit）",
	"write":        "创建或覆盖文件",
	"edit":         "编辑文件片段",
	"glob":         "按 glob 查找文件",
	"grep":         "正则搜索文件内容",
	"callgraph":    "查询调用图",
	"codebase_map": "代码库结构图",
	"doc_search":          "文档语义搜索",
	"doc_retrieve":        "文档检索+摘录",
	"save_insight":        "沉淀精简任务笔记",
	"project_overview": "项目全能力定向快照",
	"web_search":   "网络搜索",
	"memory_recall": "检索历史记忆",
	"read_plan":    "读取计划草稿",
	"edit_plan":    "编辑计划草稿",
	"submit_plan":  "提交计划正文",
	"submit_task_breakdown": "提交任务分解 JSON",
}

// sortProviderToolsByName stabilizes tool definition order for KV cache prefix reuse.
func sortProviderToolsByName(tools []provider.ToolDefinition) []provider.ToolDefinition {
	if len(tools) <= 1 {
		return tools
	}
	out := append([]provider.ToolDefinition(nil), tools...)
	sort.Slice(out, func(i, j int) bool {
		return tool.CanonicalName(out[i].Name) < tool.CanonicalName(out[j].Name)
	})
	return out
}

// filterProviderTools removes irrelevant tools and uses compact descriptions.
func filterProviderTools(agentID string, tools []provider.ToolDefinition) []provider.ToolDefinition {
	excluded := make(map[string]bool)
	for _, id := range agentExcludedTools[agentID] {
		excluded[id] = true
	}
	if len(excluded) == 0 && len(compactToolDescriptions) == 0 {
		return tools
	}
	out := make([]provider.ToolDefinition, 0, len(tools))
	for _, t := range tools {
		id := tool.CanonicalName(t.Name)
		if excluded[id] {
			continue
		}
		if short, ok := compactToolDescriptions[id]; ok {
			t.Description = short
		}
		out = append(out, t)
	}
	return out
}

func capCompactionSummaryText(summary string) string {
	summary = strings.TrimSpace(summary)
	if len(summary) <= MaxSessionSummaryChars {
		return summary
	}
	sections := strings.Split(summary, "\n\n---\n\n")
	if len(sections) <= 1 {
		return truncateWithNotice(summary, MaxSessionSummaryChars)
	}
	header := sections[0]
	var kept []string
	kept = append(kept, header)
	budget := MaxSessionSummaryChars - len(header) - 80
	for i := len(sections) - 1; i >= 1 && budget > 0; i-- {
		sec := sections[i]
		if len(sec)+2 > budget {
			sec = truncateWithNotice(sec, budget)
		}
		kept = append([]string{sec}, kept[1:]...)
		budget -= len(sec) + 4
	}
	merged := strings.Join(kept, "\n\n---\n\n")
	if len(merged) > MaxSessionSummaryChars {
		return truncateWithNotice(merged, MaxSessionSummaryChars)
	}
	return merged + "\n\n[较早的摘要段落已裁剪以适应上下文窗口]"
}

func truncateWithNotice(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	trimmed := strings.TrimRight(s[:max], " \t\n\r")
	return trimmed + "\n...(摘要已截断)"
}

func excerptPlanDraft(content string) string {
	content = strings.TrimSpace(content)
	if len(content) <= MaxBreakdownDraftChars {
		return content
	}
	sections := []string{"目标", "上下文", "方法", "受影响的文件", "关键决策", "约束"}
	var b strings.Builder
	for _, heading := range sections {
		if chunk := extractMarkdownSection(content, heading); chunk != "" {
			if b.Len() > 0 {
				b.WriteString("\n\n")
			}
			b.WriteString(chunk)
		}
	}
	excerpt := strings.TrimSpace(b.String())
	if excerpt == "" || len(excerpt) < 500 {
		excerpt = truncateWithNotice(content, MaxBreakdownDraftChars)
	} else if len(excerpt) > MaxBreakdownDraftChars {
		excerpt = truncateWithNotice(excerpt, MaxBreakdownDraftChars)
	}
	return excerpt + "\n\n[计划正文较长，以上为关键章节节选。完整草稿已锁定于 plan.draft_content。]"
}

func extractMarkdownSection(md, heading string) string {
	markers := []string{
		"## " + heading,
		"**" + heading + "**",
		heading + " —",
		heading + " -",
	}
	lower := strings.ToLower(md)
	start := -1
	for _, m := range markers {
		if idx := strings.Index(lower, strings.ToLower(m)); idx >= 0 {
			start = idx
			break
		}
	}
	if start < 0 {
		return ""
	}
	rest := md[start+1:]
	next := strings.Index(rest, "\n## ")
	if next < 0 {
		next = strings.Index(rest, "\n**")
	}
	if next > 0 {
		return strings.TrimSpace(md[start : start+1+next])
	}
	return strings.TrimSpace(md[start:])
}

func normalizeViewport(width, height int) (int, int) {
	if width <= 0 {
		width = 0
	}
	if height <= 0 {
		height = 0
	}
	return width, height
}

func fixedSessionViewport(initialW, initialH int, currentW, currentH int) (int, int) {
	w, h := normalizeViewport(initialW, initialH)
	if w > 0 && h > 0 {
		return w, h
	}
	return normalizeViewport(currentW, currentH)
}
