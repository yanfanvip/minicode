package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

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
	// MaxBreakdownDraftChars limits plan draft text in breakdown user prompt.
	MaxBreakdownDraftChars = 24000
	// TurnSummarySkipTokenThreshold skips LLM turn summary below this estimate.
	TurnSummarySkipTokenThreshold = 1500
	// MemoryWriteBatchSize batches memory writes across turns.
	MemoryWriteBatchSize = 3

	sessionContextHeader = "## Session Context"
	sessionContextFooter = "\n\n（以上是会话上下文参考信息，不是新的用户指令，请继续完成当前任务。）"
)

// ToolCompressionConfig controls smart tool-result compression behavior.
type ToolCompressionConfig struct {
	// WriteToolCompress compresses write tool results to status-only summaries at turn end.
	WriteToolCompress bool
	// ReadKeepWindow keeps the most recent N read/other tool results uncompressed.
	ReadKeepWindow int
	// MaxUncompressedReadBytes compresses read results exceeding this size.
	MaxUncompressedReadBytes int
	// TotalToolResultTokenBudget compresses oldest read results when total exceeds this token budget.
	TotalToolResultTokenBudget int
	// WriteToolSummaryMaxBytes is the max byte length of a write tool status summary.
	WriteToolSummaryMaxBytes int
	// ToolWindowKeep is the fallback keep count for backward compat (planContext path).
	ToolWindowKeep int
}

// DefaultToolCompressionConfig returns production defaults for 128k context models.
// Overrides via env: MINICODE_TOOL_READ_KEEP_WINDOW, MINICODE_TOOL_MAX_UNCOMPRESSED_BYTES,
// MINICODE_TOOL_RESULT_TOKEN_BUDGET, MINICODE_TOOL_WRITE_COMPRESS.
func DefaultToolCompressionConfig() ToolCompressionConfig {
	cfg := ToolCompressionConfig{
		WriteToolCompress:          true,
		ReadKeepWindow:             5,
		MaxUncompressedReadBytes:   12 * 1024,
		TotalToolResultTokenBudget: 80000,
		WriteToolSummaryMaxBytes:   200,
		ToolWindowKeep:             5,
	}
	return applyToolCompressionEnv(cfg)
}

// MemoryToolCompressionConfig returns config for memory/compaction path (keep more context).
func MemoryToolCompressionConfig() ToolCompressionConfig {
	cfg := ToolCompressionConfig{
		WriteToolCompress:          true,
		ReadKeepWindow:             8,
		MaxUncompressedReadBytes:   16 * 1024,
		TotalToolResultTokenBudget: 100000,
		WriteToolSummaryMaxBytes:   200,
		ToolWindowKeep:             8,
	}
	return applyToolCompressionEnv(cfg)
}

func applyToolCompressionEnv(cfg ToolCompressionConfig) ToolCompressionConfig {
	if v := os.Getenv("MINICODE_TOOL_READ_KEEP_WINDOW"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			cfg.ReadKeepWindow = n
			cfg.ToolWindowKeep = n
		}
	}
	if v := os.Getenv("MINICODE_TOOL_MAX_UNCOMPRESSED_BYTES"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.MaxUncompressedReadBytes = n
		}
	}
	if v := os.Getenv("MINICODE_TOOL_RESULT_TOKEN_BUDGET"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.TotalToolResultTokenBudget = n
		}
	}
	if v := os.Getenv("MINICODE_TOOL_WRITE_COMPRESS"); v != "" {
		cfg.WriteToolCompress = v == "1" || strings.EqualFold(v, "true")
	}
	return cfg
}

// messageConvertOpts controls convertMessages behavior for KV and token savings.
type messageConvertOpts struct {
	injectDate bool
}

func convertOptsForTurn(all []*session.MessageWithParts, turnStartIdx int) messageConvertOpts {
	return messageConvertOpts{
		injectDate: shouldInjectSessionDate(all, turnStartIdx),
	}
}

func convertOptsForMemoryTurn(all []*session.MessageWithParts, turnStartIdx int) messageConvertOpts {
	return messageConvertOpts{
		injectDate: shouldInjectSessionDate(all, turnStartIdx),
	}
}

func formatMemorySessionSummary(memoryText string) string {
	memoryText = strings.TrimSpace(memoryText)
	if memoryText == "" {
		return ""
	}
	// Keep the memory block a single "---"-delimited L1 section: the composed
	// block embeds MEMORY.md + orientation + agentic memory, any of which may
	// contain "\n\n---\n\n" themselves. Without flattening, stripMemoryFromL1
	// splits the block and misclassifies the trailing pieces (volatile Last
	// Question/Response, orientation) as the immutable compaction checkpoint —
	// flipping the prefix hash every step and persisting them into the DB.
	memoryText = flattenL1Section(memoryText)
	return memoryL1Header + "\n\n" + memoryText
}

// flattenL1Section collapses "\n\n---\n\n" inside one L1 block body so the block
// stays a single "---"-delimited section. Model-written progress/summaries may
// contain markdown horizontal rules; without flattening, stripEphemeralL1Blocks
// splits the block and misclassifies its trailing pieces as the immutable
// compaction checkpoint — polluting the persisted summary and flipping the
// prefix hash every step.
func flattenL1Section(text string) string {
	return strings.ReplaceAll(text, "\n\n---\n\n", "\n\n")
}

const memoryL1Header = "## Agentic Memory Context"

// ephemeralL1BlockTitles are the per-step rebuilt L1 blocks prepended around
// the memory/compaction payload. They change whenever todos, progress or task
// summaries change and must never be treated as the stable compaction
// checkpoint (prefix hash) nor persisted to the session row.
var ephemeralL1BlockTitles = []string{
	memoryL1Header,
	taskBlockTitle,
	previousSessionBlockTitle,
	"## 历史任务摘要",
	"## 历史对话摘要",
}

// stripEphemeralL1Blocks drops the per-step rebuilt L1 blocks (memory, task
// todos, task summaries, previous session, fallback history) and returns only
// the stable compaction checkpoint. Used both for prefix-hash attribution and
// before persisting the compaction summary.
func stripEphemeralL1Blocks(l1 string) string {
	l1 = strings.TrimSpace(l1)
	if l1 == "" {
		return ""
	}
	sections := strings.Split(l1, "\n\n---\n\n")
	kept := make([]string, 0, len(sections))
	for _, s := range sections {
		trimmed := strings.TrimSpace(s)
		ephemeral := false
		for _, title := range ephemeralL1BlockTitles {
			if strings.HasPrefix(trimmed, title) {
				ephemeral = true
				break
			}
		}
		if !ephemeral {
			kept = append(kept, s)
		}
	}
	return strings.TrimSpace(strings.Join(kept, "\n\n---\n\n"))
}

// dynamicL0MaxChars caps the MEMORY.md body moved out of the system prompt
// into L1's per-turn memory block.
const dynamicL0MaxChars = 24_000

// stripMemoryFromL1 splits composed L1 into memory (static per loop) and compaction parts.
// The memory block may sit anywhere among "---"-separated sections (task
// summaries and open-items blocks are prepended ahead of it), so scanning
// every section is required for correct prefix-hash attribution.
func stripMemoryFromL1(l1 string) (memoryPart, compactionPart string) {
	l1 = strings.TrimSpace(l1)
	if l1 == "" {
		return "", ""
	}
	sections := strings.Split(l1, "\n\n---\n\n")
	memIdx := -1
	for i, s := range sections {
		if strings.HasPrefix(strings.TrimSpace(s), memoryL1Header) {
			memIdx = i
			break
		}
	}
	if memIdx < 0 {
		return "", l1
	}
	memBlock := strings.TrimSpace(sections[memIdx])
	if memBlock == memoryL1Header {
		memBlock = ""
	}
	rest := make([]string, 0, len(sections)-1)
	rest = append(rest, sections[:memIdx]...)
	rest = append(rest, sections[memIdx+1:]...)
	return memBlock, strings.TrimSpace(strings.Join(rest, "\n\n---\n\n"))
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
		return capCompactionSummaryText(memoryPart)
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

// sessionDateForMessage returns a stable calendar date for date injection.
// Uses the user message CreatedAt so history prefixes never change after midnight.
// CreatedAt<=0 falls back to local today (new/unsaved messages only).
func sessionDateForMessage(createdAtMs int64) string {
	if createdAtMs > 0 {
		return time.UnixMilli(createdAtMs).In(time.Local).Format("2006-01-02")
	}
	return time.Now().In(time.Local).Format("2006-01-02")
}

// compressToolResultsSmart implements smart tiered tool-result compression on in-memory
// provider messages (used by compaction pre-pass). Prefer ApplyToolResultCompression
// for durable turn-end updates so history stays stable across steps.
func compressToolResultsSmart(msgs []provider.ModelMessage, cfg ToolCompressionConfig) []provider.ModelMessage {
	if len(msgs) == 0 {
		return msgs
	}

	out := make([]provider.ModelMessage, len(msgs))
	copy(out, msgs)

	type toolMsg struct {
		idx        int
		name       string
		content    string
		compressed bool
		write      bool
		windowed   bool
	}
	var toolMsgs []toolMsg

	for i := range out {
		if out[i].Role != "tool" {
			continue
		}
		name := tool.CanonicalName(out[i].Name)
		if isOrientationTool(name) {
			continue
		}

		var content string
		if out[i].Content != nil {
			_ = json.Unmarshal(out[i].Content, &content)
		}

		toolMsgs = append(toolMsgs, toolMsg{
			idx:        i,
			name:       name,
			content:    content,
			compressed: isAlreadyCompressed(content),
			write:      isWriteTool(name),
			windowed:   !isWriteTool(name),
		})
	}

	if len(toolMsgs) == 0 {
		return out
	}

	if cfg.WriteToolCompress {
		for _, tm := range toolMsgs {
			if tm.compressed || !tm.write {
				continue
			}
			summary := summarizeWriteToolResult(tm.name, tm.content, cfg.WriteToolSummaryMaxBytes)
			out[tm.idx].Content, _ = json.Marshal(summary)
			out[tm.idx].Images = nil
		}
	}

	type windowMsg struct {
		idx     int
		name    string
		content string
		bytes   int
	}
	var windowed []windowMsg
	for _, tm := range toolMsgs {
		if tm.compressed || !tm.windowed {
			continue
		}
		windowed = append(windowed, windowMsg{
			idx:     tm.idx,
			name:    tm.name,
			content: tm.content,
			bytes:   len(tm.content),
		})
	}

	compressSet := make(map[int]bool)
	for _, r := range windowed {
		if r.bytes > cfg.MaxUncompressedReadBytes {
			compressSet[r.idx] = true
		}
	}

	uncompressedCount := 0
	for _, r := range windowed {
		if !compressSet[r.idx] {
			uncompressedCount++
		}
	}
	if uncompressedCount > cfg.ReadKeepWindow {
		excess := uncompressedCount - cfg.ReadKeepWindow
		for _, r := range windowed {
			if excess <= 0 {
				break
			}
			if !compressSet[r.idx] {
				compressSet[r.idx] = true
				excess--
			}
		}
	}

	if cfg.TotalToolResultTokenBudget > 0 {
		totalReadTokens := 0
		for _, r := range windowed {
			if !compressSet[r.idx] {
				totalReadTokens += r.bytes / 4
			}
		}
		for _, r := range windowed {
			if totalReadTokens <= cfg.TotalToolResultTokenBudget {
				break
			}
			if !compressSet[r.idx] {
				compressSet[r.idx] = true
				totalReadTokens -= r.bytes / 4
			}
		}
	}

	for _, r := range windowed {
		if !compressSet[r.idx] {
			continue
		}
		summary := summarizeStaleToolResult(r.name, r.content)
		out[r.idx].Content, _ = json.Marshal(summary)
		out[r.idx].Images = nil
	}

	return out
}

// toolPartRef points at a tool part inside session messages for persistence.
type toolPartRef struct {
	msgIdx   int
	partIdx  int
	part     *session.Part
	data     session.ToolPartData
	content  string
	name     string
	write    bool
	windowed bool
}

// PlanToolResultCompression decides which tool parts should be compressed (does not mutate).
func PlanToolResultCompression(messages []*session.MessageWithParts, cfg ToolCompressionConfig) []toolPartRef {
	var refs []toolPartRef
	for mi, m := range messages {
		for pi := range m.Parts {
			p := &m.Parts[pi]
			if p.Type != session.PartTool {
				continue
			}
			var data session.ToolPartData
			if json.Unmarshal(p.Data, &data) != nil {
				continue
			}
			if data.State.Status != session.ToolCompleted && data.State.Status != session.ToolError {
				continue
			}
			name := tool.CanonicalName(data.Tool)
			if isOrientationTool(name) {
				continue
			}
			content := ""
			if data.State.Output != nil {
				content = *data.State.Output
			} else if data.State.Error != nil {
				content = "Error: " + *data.State.Error
			}
			if isAlreadyCompressed(content) {
				continue
			}
			refs = append(refs, toolPartRef{
				msgIdx:   mi,
				partIdx:  pi,
				part:     p,
				data:     data,
				content:  content,
				name:     name,
				write:    isWriteTool(name),
				windowed: !isWriteTool(name),
			})
		}
	}
	return refs
}

// ApplyToolResultCompression mutates tool parts in-memory: replaces Output with the
// compressed summary directly (原文不再保留 OriginalOutput——入库与展示即压缩后内容).
// Returns parts that changed (caller should UpdatePart).
func ApplyToolResultCompression(messages []*session.MessageWithParts, cfg ToolCompressionConfig) []*session.Part {
	refs := PlanToolResultCompression(messages, cfg)
	if len(refs) == 0 {
		return nil
	}

	compressIdx := make(map[int]bool)

	if cfg.WriteToolCompress {
		for i, r := range refs {
			if r.write {
				compressIdx[i] = true
			}
		}
	}

	var windowIdx []int
	for i, r := range refs {
		if r.windowed {
			windowIdx = append(windowIdx, i)
		}
	}

	marked := make(map[int]bool)
	for _, i := range windowIdx {
		if len(refs[i].content) > cfg.MaxUncompressedReadBytes {
			marked[i] = true
		}
	}
	uncompressed := 0
	for _, i := range windowIdx {
		if !marked[i] {
			uncompressed++
		}
	}
	if uncompressed > cfg.ReadKeepWindow {
		excess := uncompressed - cfg.ReadKeepWindow
		for _, i := range windowIdx {
			if excess <= 0 {
				break
			}
			if !marked[i] {
				marked[i] = true
				excess--
			}
		}
	}
	if cfg.TotalToolResultTokenBudget > 0 {
		total := 0
		for _, i := range windowIdx {
			if !marked[i] {
				total += len(refs[i].content) / 4
			}
		}
		for _, i := range windowIdx {
			if total <= cfg.TotalToolResultTokenBudget {
				break
			}
			if !marked[i] {
				marked[i] = true
				total -= len(refs[i].content) / 4
			}
		}
	}
	for i := range marked {
		compressIdx[i] = true
	}

	var updated []*session.Part
	for i, r := range refs {
		if !compressIdx[i] {
			continue
		}
		var summary string
		if r.write {
			summary = summarizeWriteToolResult(r.name, r.content, cfg.WriteToolSummaryMaxBytes)
		} else {
			summary = summarizeStaleToolResult(r.name, r.content)
		}
		data := r.data
		sum := summary
		data.State.Output = &sum
		raw, err := json.Marshal(data)
		if err != nil {
			continue
		}
		r.part.Data = raw
		r.part.UpdatedAt = session.Now()
		messages[r.msgIdx].Parts[r.partIdx] = *r.part
		updated = append(updated, r.part)
	}
	return updated
}

// formatToolSchemaForL0 builds a stable "## Available Tools" block (name + description only).
func formatToolSchemaForL0(tools []provider.ToolDefinition) string {
	if len(tools) == 0 {
		return ""
	}
	sorted := sortProviderToolsByName(tools)
	var b strings.Builder
	b.WriteString("## Available Tools\n")
	for _, t := range sorted {
		b.WriteString("- ")
		b.WriteString(tool.CanonicalName(t.Name))
		b.WriteByte('\n')
	}
	return strings.TrimRight(b.String(), "\n")
}

// splitSessionContextByVolatility splits the composed L1 summary by how often
// each block changes:
//
//   - stable: everything except the task/todo block (memory, compaction
//     checkpoint, historical summaries, previous-session digest). These change
//     once per turn at most, so they belong inside the cached prefix (first
//     user message) where the provider reuses them across steps.
//   - volatile: the task/todo block (## 任务与待办) — todo check-offs and
//     progress edits change it on nearly every step, so it rides the trailing
//     Session Context message outside the cache breakpoint.
//
// Sending the whole 7-9K L1 as the trailing message put even the static
// MEMORY.md block outside the breakpoint, capping the hit rate at
// 1 - tail/input (observed 79-82% at 50K input vs 95%+ before).
func splitSessionContextByVolatility(summary string) (stable, volatile string) {
	summary = strings.TrimSpace(summary)
	if summary == "" {
		return "", ""
	}
	sections := strings.Split(summary, "\n\n---\n\n")
	stableParts := make([]string, 0, len(sections))
	volatileParts := make([]string, 0, 2)
	for _, s := range sections {
		if strings.HasPrefix(strings.TrimSpace(s), taskBlockTitle) {
			volatileParts = append(volatileParts, s)
			continue
		}
		stableParts = append(stableParts, s)
	}
	stable = strings.TrimSpace(strings.Join(stableParts, "\n\n---\n\n"))
	volatile = strings.TrimSpace(strings.Join(volatileParts, "\n\n---\n\n"))
	return stable, volatile
}

// stableContextMarker separates the original first-user text from the appended
// stable L1 blocks. The leading "\n\n---\n" keeps it distinct from a user
// message that merely mentions the header at position 0.
const stableContextMarker = "\n\n---\n" + sessionContextHeader + "\n"

// injectStableSessionContextIntoFirstUser appends the stable L1 blocks to the
// first user text message (legacy position, inside the provider prefix cache).
//
// The appended bytes are identical across steps within a turn, so the prefix
// from messages[1] onward stays cacheable; only the volatile task/todo block
// (which changes every step) is kept out, riding the trailing message instead.
// The message is rebuilt from the DB each step and never persisted with the
// injection, so an existing marker is refreshed in place rather than stacked.
func injectStableSessionContextIntoFirstUser(msgs []provider.ModelMessage, stable string) ([]provider.ModelMessage, bool) {
	stable = strings.TrimSpace(stable)
	if stable == "" || len(msgs) == 0 {
		return msgs, false
	}
	appendix := stableContextMarker + stable

	out := make([]provider.ModelMessage, len(msgs))
	copy(out, msgs)
	for i := range out {
		if out[i].Role != "user" || out[i].ToolCallID != "" || len(out[i].ToolCalls) > 0 {
			continue
		}
		var text string
		if out[i].Content != nil {
			_ = json.Unmarshal(out[i].Content, &text)
		}
		if idx := strings.Index(text, stableContextMarker); idx >= 0 {
			// Already injected earlier this step — refresh only the appended
			// part; the user's original text keeps its exact bytes.
			text = text[:idx] + appendix
		} else {
			text = strings.TrimSpace(text) + appendix
		}
		out[i].Content, _ = json.Marshal(text)
		return out, true
	}
	// No user message to anchor to — caller folds stable into the tail.
	return out, false
}

// injectSessionContextAsTrailing appends the volatile L1 blocks (task/todo
// checklist) as a dedicated trailing user message after the last message.
//
// The task list changes on nearly every step; embedding it into the first user
// message mutated the request prefix from messages[1] onward, so a single todo
// line added or checked off invalidated the whole provider prefix cache
// (observed: 97.6% hit → 9% hit). Appending it at the tail keeps system +
// history byte-identical; the cache breakpoint skips this last message
// (BreakpointSkipLast) so only its few hundred tokens are reprocessed.
//
// The message is never persisted into the session — each request rebuilds it
// from the current summary, so the result must stay idempotent (an existing
// trailing context message is replaced, not duplicated).
func injectSessionContextAsTrailing(msgs []provider.ModelMessage, summary string) ([]provider.ModelMessage, bool) {
	summary = strings.TrimSpace(summary)
	if summary == "" || len(msgs) == 0 {
		return msgs, false
	}
	text := sessionContextHeader + "\n" + summary +
		sessionContextFooter
	content, _ := json.Marshal(text)

	out := make([]provider.ModelMessage, len(msgs))
	copy(out, msgs)

	last := &out[len(out)-1]
	if last.Role == "user" && last.ToolCallID == "" && len(last.ToolCalls) == 0 {
		var cur string
		if last.Content != nil {
			_ = json.Unmarshal(last.Content, &cur)
		}
		if strings.HasPrefix(cur, sessionContextHeader+"\n") && strings.HasSuffix(cur, sessionContextFooter) {
			// Already the trailing context message — refresh it in place.
			// Strict prefix+suffix match: a real user message that merely
			// mentions the header must never be overwritten.
			last.Content = content
			return out, true
		}
	}
	out = append(out, provider.ModelMessage{Role: "user", Content: content})
	return out, true
}

// isAlreadyCompressed detects tool results that were compressed in a prior iteration.
func isAlreadyCompressed(content string) bool {
	content = strings.TrimSpace(content)
	if content == "" {
		return false
	}
	if strings.HasPrefix(content, "[较早的") || strings.HasPrefix(content, "[当前 ") {
		return true
	}
	if strings.HasPrefix(content, "✅ ") || strings.HasPrefix(content, "❌ ") || strings.HasPrefix(content, "⚠️ ") {
		return true
	}
	if strings.HasPrefix(content, "[") && strings.Contains(content, ": omitted") {
		return true
	}
	return false
}

// isWriteTool returns true for tools that mutate state.
func isWriteTool(name string) bool {
	switch name {
	case "edit", "write", "submit_plan", "edit_plan",
		"submit_task_breakdown", "submit_doc_index", "callgraph_sync",
		"clear":
		return true
	default:
		return false
	}
}

// isReadTool returns true for tools kept in the sliding window when uncompressed.
func isReadTool(name string) bool {
	switch name {
	case "read", "grep", "glob", "bash", "browser_search",
		"callgraph", "doc_retrieve",
		"project_context", "memory_recall", "read_plan":
		return true
	default:
		return false
	}
}

// isOrientationTool returns true for tools that should never be compressed.
func isOrientationTool(name string) bool {
	switch name {
	case "project_context", "doc_retrieve", "notebook",
		"callgraph", "memory_recall":
		return true
	default:
		return false
	}
}

// summarizeWriteToolResult compresses a write-tool result to a status-only summary.
// Error and warn keep truncated original text; plain success collapses to "✅ ok".
func summarizeWriteToolResult(toolName, content string, maxBytes int) string {
	name := tool.CanonicalName(toolName)
	content = strings.TrimSpace(content)

	if content == "" {
		return fmt.Sprintf("✅ %s: ok", name)
	}

	lower := strings.ToLower(content)
	clip := func(s string) string {
		if maxBytes <= 0 || len(s) <= maxBytes {
			return s
		}
		// 按字节截断但回退到 UTF-8 rune 边界，避免切碎多字节字符。
		cut := maxBytes
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		return s[:cut] + "…"
	}
	// Error wins over warn when both markers appear.
	if strings.Contains(lower, "error") || strings.Contains(lower, "failed") || strings.Contains(lower, "失败") {
		return fmt.Sprintf("❌ %s: %s", name, clip(content))
	}
	if strings.Contains(lower, "warn") || strings.Contains(lower, "warning") ||
		strings.Contains(content, "警告") || strings.Contains(content, "⚠️") {
		return fmt.Sprintf("⚠️ %s: %s", name, clip(content))
	}
	return fmt.Sprintf("✅ %s: ok", name)
}

// summarizeStaleToolResult 对陈旧的工具输出做启发式结构化抽取：按工具类型保留
// 结构化统计（行数/匹配数/路径数/字节数）与头尾片段，替代纯占位符——模型据此可
// 判断是否需要重新调用工具，而不必盲目重调。输出以 "[较早的" 开头，
// isAlreadyCompressed 可识别，防止重复压缩。
func summarizeStaleToolResult(toolName, content string) string {
	name := tool.CanonicalName(toolName)
	content = strings.TrimSpace(content)
	if content == "" {
		return fmt.Sprintf("[%s: omitted — re-call to refresh]", name)
	}
	lines := strings.Split(content, "\n")
	head, tail := edgeLines(lines)
	switch name {
	case "read":
		return fmt.Sprintf("[较早的 read 结果已省略 — 共 %d 行，开头：%s；结尾：%s。如需再次查看请重新 read]",
			len(lines), head, tail)
	case "grep":
		return fmt.Sprintf("[较早的 grep 结果已省略 — %d 条匹配，前几条：%s。如需结果请重新 grep]",
			countNonEmptyLines(lines), strings.Join(firstNonEmptyLines(lines, 3, 60), " | "))
	case "glob":
		return fmt.Sprintf("[较早的 glob 结果已省略 — %d 个路径，前几个：%s。如需列表请重新 glob]",
			countNonEmptyLines(lines), strings.Join(firstNonEmptyLines(lines, 3, 60), " "))
	case "bash":
		return fmt.Sprintf("[较早的 bash 输出已省略 — %d 字节，开头：%s；结尾：%s。如需输出请重新运行]",
			len(content), head, tail)
	default:
		return fmt.Sprintf("[较早的 %s 结果已省略 — %d 字节，开头：%s。如需查看请重新调用]",
			name, len(content), head)
	}
}

// clipRunes 按 rune 数截断并追加省略号，不切碎 UTF-8 多字节字符。
func clipRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	rs := []rune(s)
	if len(rs) <= max {
		return s
	}
	return string(rs[:max]) + "…"
}

// edgeLines 取首尾非空行（各截断到 80 rune），用于结构化摘要的开头/结尾片段。
func edgeLines(lines []string) (head, tail string) {
	ne := make([]string, 0, len(lines))
	for _, l := range lines {
		if t := strings.TrimSpace(l); t != "" {
			ne = append(ne, t)
		}
	}
	if len(ne) == 0 {
		return "", ""
	}
	return clipRunes(ne[0], 80), clipRunes(ne[len(ne)-1], 80)
}

// firstNonEmptyLines 取前 n 条非空行，每条截断到 maxPer 条 rune。
func firstNonEmptyLines(lines []string, n, maxPer int) []string {
	out := make([]string, 0, n)
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if t == "" {
			continue
		}
		out = append(out, clipRunes(t, maxPer))
		if len(out) >= n {
			break
		}
	}
	if len(out) == 0 {
		return []string{"（空）"}
	}
	return out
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
	"task":      {"read_plan", "edit_plan", "submit_plan", "ask_user"},
	"chat":      {"bash", "write", "edit"},
	"breakdown": {"browser_search"},
	"note":      {"write", "edit"},
	"index":     {"write", "edit", "browser_search"},
}

var compactToolDescriptions = map[string]string{
	"bash":                  "运行 shell 周令",
	"read":                  "读取文件（offset/limit）",
	"write":                 "创建或覆盖文件",
	"edit":                  "编辑文件片段",
	"glob":                  "按 glob 查找文件",
	"grep":                  "正则搜索文件内容",
	"callgraph":             "查询调用图：符号搜索 search/explore；调用链 callers/callees/reachable",
	"doc_retrieve":          "文档检索+摘录",
	"notebook":              "沉淀精简任务笔记",
	"task_summary":          "任务进度/TODO 清单/总结/遗留事项",
	"project_context":       "项目上下文（overview/doc_tree）",
	"browser_search":        "网络搜索",
	"memory_recall":         "检索历史记忆",
	"ask_user":              "向用户提问并给出选项（最多 5 个、单选）",
	"read_plan":             "读取计划草稿",
	"edit_plan":             "编辑计划草稿",
	"submit_plan":           "提交计划正文",
	"submit_task_breakdown": "提交任务分解 JSON",
}

// compactCallgraphParameters is a read-only subset of the callgraph tool's
// JSON schema. It strips 5 write-only parameters (node, edge, nodes, edges,
// file_path) that no agent role calls directly — call graph mutations only
// happen on explicit sync actions (sync_changed/sync_file), never automatically.
// This saves ~909 tokens per request across all roles.
var compactCallgraphParameters = json.RawMessage(`{
  "type": "object",
  "required": ["action", "directory"],
  "properties": {
    "action": {
      "type": "string",
      "description": "以下之一：stats、lookup、search、explore、refs、accesses、implementations、neighbors、nodes、edges、callees、callers、reachable、sync_changed、check_changed、sync_file、clear\n\nsearch/lookup/explore：搜索代码符号（函数/方法/类型名），不是搜索文档内容。\nexplore：一次性搜索+callers+callees，替代 search→callers+callees 的多步调用。\nsync_changed：增量更新索引到与磁盘一致（只处理变化的文件；代码修改不会自动同步，改完代码后需要时调用）。check_changed：仅报告过期文件，不做写入。"    },
    "directory": {
      "type": "string",
      "description": "项目目录（通常是工作目录）"
    },
    "node_id": {
      "type": "integer",
      "description": "节点 ID（先用 search/lookup 获取）。需要它的 action：callees、callers、reachable、refs、accesses、implementations、edges"
    },
    "package": {
      "type": "string",
      "description": "用于 nodes 查询的包过滤器"
    },
    "kind": {
      "type": "string",
      "description": "用于 nodes 查询的节点类型过滤器。可调用：function、method、constructor、init。结构性：type、interface、enum。值类型：const、variable。组织型：module、macro。"
    },
    "query": {
      "type": "string",
      "description": "search/lookup/explore 时的代码符号查询：匹配函数名、方法名、类型名、签名（不区分大小写的子串）。注意：这是搜索代码符号，不是搜索文档内容（文档搜索请用 doc_retrieve）。"
    },
    "limit": {
      "type": "integer",
      "description": "search/lookup 最大结果数（默认 20，最大 100）"
    },
    "file": {
      "type": "string",
      "description": "search 时可选文件路径过滤"
    },
    "max_depth": {
      "type": "integer",
      "description": "reachable 最大深度（默认 5，最大 10）"
    },
    "depth": {
      "type": "integer",
      "description": "neighbors 的展开深度（默认 1，最大 3）。1=直接邻居，2=邻居的邻居"
    }
  }
}`)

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
		// Replace callgraph schema with read-only subset (strips write params).
		if id == "callgraph" && len(compactCallgraphParameters) > 0 {
			t.Parameters = compactCallgraphParameters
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
