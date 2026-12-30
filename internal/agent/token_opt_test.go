package agent

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/provider"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

func TestShouldInjectSessionDate(t *testing.T) {
	msgs := []*session.MessageWithParts{
		{Info: session.MessageInfo{Role: session.RoleUser}, Parts: []session.Part{{Type: session.PartText, Data: jsonTextPart("first")}}},
		{Info: session.MessageInfo{Role: session.RoleAssistant}, Parts: []session.Part{{Type: session.PartText, Data: jsonTextPart("ok")}}},
		{Info: session.MessageInfo{Role: session.RoleUser}, Parts: []session.Part{{Type: session.PartText, Data: jsonTextPart("second")}}},
	}
	if !shouldInjectSessionDate(msgs, 0) {
		t.Fatal("first turn should inject date")
	}
	if shouldInjectSessionDate(msgs, 2) {
		t.Fatal("second turn should not inject date")
	}
}

func TestConvertMessages_DateFromMessageCreatedAtStable(t *testing.T) {
	// Fixed historical CreatedAt — must not follow wall clock when converting.
	created := time.Date(2024, 3, 15, 18, 30, 0, 0, time.Local).UnixMilli()
	msgs := []*session.MessageWithParts{
		{
			Info:  session.MessageInfo{Role: session.RoleUser, CreatedAt: created},
			Parts: []session.Part{{Type: session.PartText, Data: jsonTextPart("hello")}},
		},
	}
	opts := messageConvertOpts{injectDate: true}
	out1 := convertMessages(msgs, opts)
	out2 := convertMessages(msgs, opts)
	if len(out1) != 1 || len(out2) != 1 {
		t.Fatalf("expected 1 message, got %d / %d", len(out1), len(out2))
	}
	var text1, text2 string
	_ = json.Unmarshal(out1[0].Content, &text1)
	_ = json.Unmarshal(out2[0].Content, &text2)
	wantPrefix := "[Current date: 2024-03-15]\n\nhello"
	if text1 != wantPrefix {
		t.Fatalf("date must come from CreatedAt, got %q", text1)
	}
	if text1 != text2 {
		t.Fatalf("re-convert must be byte-stable:\n%s\nvs\n%s", text1, text2)
	}
}

func TestCompressStaleToolResults(t *testing.T) {
	full := strings.Repeat("x", 500)
	msgs := []provider.ModelMessage{
		{Role: "tool", Name: "read", Content: mustJSONStr(full)},
		{Role: "tool", Name: "grep", Content: mustJSONStr(full)},
		{Role: "tool", Name: "read", Content: mustJSONStr(full)},
		{Role: "tool", Name: "read", Content: mustJSONStr(full)},
	}
	cfg := DefaultToolCompressionConfig()
	cfg.ReadKeepWindow = 2
	cfg.ToolWindowKeep = 2
	out := compressToolResultsSmart(msgs, cfg)
	if len(out) != 4 {
		t.Fatalf("expected 4 messages, got %d", len(out))
	}
	var first string
	_ = json.Unmarshal(out[0].Content, &first)
	if !isAlreadyCompressed(first) {
		t.Fatalf("expected truncated first tool result, got %q", first)
	}
	var last string
	_ = json.Unmarshal(out[3].Content, &last)
	if last != full {
		t.Fatalf("expected last tool result preserved")
	}
}

func TestCapCompactionSummaryText(t *testing.T) {
	long := strings.Repeat("a", MaxSessionSummaryChars+1000)
	capped := capCompactionSummaryText(long)
	if len(capped) > MaxSessionSummaryChars+200 {
		t.Fatalf("summary not capped enough: %d", len(capped))
	}
}

func TestLimitSummarySections(t *testing.T) {
	sections := make([]string, 0, 10)
	sections = append(sections, summarySectionHeader)
	for i := 1; i <= 8; i++ {
		sections = append(sections, fmt.Sprintf("section %d", i))
	}
	long := strings.Join(sections, "\n\n---\n\n")
	limited := limitSummarySections(long, MaxSummarySections)
	parts := strings.Split(limited, "\n\n---\n\n")
	if len(parts) > MaxSummarySections {
		t.Fatalf("expected at most %d sections, got %d", MaxSummarySections, len(parts))
	}
	if !strings.Contains(limited, "section 8") {
		t.Fatal("should keep most recent section")
	}
}

func TestComposeL1Summary_MemoryOnly(t *testing.T) {
	got := composeL1Summary("fact one", "")
	if !strings.Contains(got, memoryL1Header) || !strings.Contains(got, "fact one") {
		t.Fatalf("unexpected memory L1: %q", got)
	}
}

func TestStripMemoryFromL1(t *testing.T) {
	full := composeL1Summary("mem", "compaction text")
	mem, comp := stripMemoryFromL1(full)
	if mem == "" || comp != "compaction text" {
		t.Fatalf("split failed: mem=%q comp=%q", mem, comp)
	}
	_, compOnly := stripMemoryFromL1("plain summary")
	if compOnly != "plain summary" {
		t.Fatalf("expected plain summary, got %q", compOnly)
	}
}

func TestStripMemoryFromL1_MemoryBlockNotFirst(t *testing.T) {
	// Task summaries / open-items blocks are prepended ahead of the memory
	// block; the memory section must still be recognized and stripped.
	memBlock := composeL1Summary("动态内容", "")
	l1 := "## 遗留事项（未完成）\n\n- [todo][itm_a] x\n\n---\n\n" + memBlock + "\n\n---\n\ncompaction text"
	mem, comp := stripMemoryFromL1(l1)
	if !strings.Contains(mem, "动态内容") {
		t.Fatalf("memory block not extracted: %q", mem)
	}
	if strings.Contains(comp, memoryL1Header) || !strings.Contains(comp, "遗留事项") || !strings.Contains(comp, "compaction text") {
		t.Fatalf("compaction part wrong: %q", comp)
	}
}

func TestStripMemoryFromL1_MemoryBlockLast(t *testing.T) {
	memBlock := composeL1Summary("尾部记忆", "")
	l1 := "## 历史任务摘要\n\nabc\n\n---\n\n" + memBlock
	mem, comp := stripMemoryFromL1(l1)
	if !strings.Contains(mem, "尾部记忆") {
		t.Fatalf("memory block not extracted: %q", mem)
	}
	if !strings.Contains(comp, "历史任务摘要") {
		t.Fatalf("compaction part wrong: %q", comp)
	}
}

func TestExcerptPlanDraft(t *testing.T) {
	short := "## 目标\n实现 X"
	if got := excerptPlanDraft(short); got != short {
		t.Fatalf("short draft should be unchanged")
	}
	long := strings.Repeat("正文", 20000)
	got := excerptPlanDraft(long)
	if len(got) > MaxBreakdownDraftChars+300 {
		t.Fatalf("excerpt too long: %d", len(got))
	}
}

func TestFilterProviderTools_BuildExcludesPlanTools(t *testing.T) {
	tools := []provider.ToolDefinition{
		{Name: "read"},
		{Name: "submit_plan"},
		{Name: "read_plan"},
	}
	out := filterProviderTools("build", tools)
	for _, td := range out {
		if td.Name == "submit_plan" || td.Name == "read_plan" {
			t.Fatalf("build agent should not include %s", td.Name)
		}
	}
}

func TestFilterProviderTools_CallgraphSchemaTrimmed(t *testing.T) {
	// The callgraph tool should always get the compact read-only schema,
	// stripping write-only params (node, edge, nodes, edges, file_path).
	tools := []provider.ToolDefinition{
		{Name: "callgraph", Parameters: json.RawMessage(`{"type":"object","properties":{"action":{},"directory":{},"file_path":{},"node":{},"edge":{},"nodes":{},"edges":{}}}`)},
	}
	out := filterProviderTools("build", tools)
	if len(out) != 1 {
		t.Fatalf("expected 1 tool, got %d", len(out))
	}
	var schema struct {
		Properties map[string]any `json:"properties"`
	}
	if err := json.Unmarshal(out[0].Parameters, &schema); err != nil {
		t.Fatalf("unmarshal compact schema: %v", err)
	}
	// Write-only params must be stripped.
	for _, p := range []string{"node", "edge", "nodes", "edges", "file_path"} {
		if _, ok := schema.Properties[p]; ok {
			t.Errorf("compact schema should not contain %q", p)
		}
	}
	// Read-only params must be preserved.
	for _, p := range []string{"action", "directory", "query", "node_id"} {
		if _, ok := schema.Properties[p]; !ok {
			t.Errorf("compact schema should contain %q", p)
		}
	}
}

func TestShouldSkipTurnSummary(t *testing.T) {
	short := []provider.ModelMessage{
		{Role: "user", Content: mustJSONStr("hi")},
		{Role: "assistant", Content: mustJSONStr("hello")},
	}
	if !shouldSkipTurnSummary(short) {
		t.Fatal("short turn should skip summary")
	}
}

func jsonTextPart(text string) []byte {
	b, _ := json.Marshal(session.TextPartData{Text: text})
	return b
}

func mustJSONStr(s string) []byte {
	b, _ := json.Marshal(s)
	return b
}

// --- New tests for smart tool compression ---

func TestCompressToolResultsSmart_SkipsAlreadyCompressed(t *testing.T) {
	compressed := "[read: omitted — re-call to refresh]"
	msgs := []provider.ModelMessage{
		{Role: "tool", Name: "read", Content: mustJSONStr(compressed)},
		{Role: "tool", Name: "read", Content: mustJSONStr(strings.Repeat("x", 500))},
	}
	cfg := DefaultToolCompressionConfig()
	cfg.ReadKeepWindow = 1
	out := compressToolResultsSmart(msgs, cfg)

	// First message already compressed → unchanged.
	var first string
	_ = json.Unmarshal(out[0].Content, &first)
	if first != compressed {
		t.Fatalf("already-compressed result should not be re-compressed, got %q", first)
	}
}

func TestCompressToolResultsSmart_WriteToolsGetStatusSummary(t *testing.T) {
	msgs := []provider.ModelMessage{
		{Role: "tool", Name: "edit", Content: mustJSONStr("File modified successfully")},
		{Role: "tool", Name: "write", Content: mustJSONStr("Error: permission denied")},
	}
	cfg := DefaultToolCompressionConfig()
	out := compressToolResultsSmart(msgs, cfg)

	var editResult, writeResult string
	_ = json.Unmarshal(out[0].Content, &editResult)
	_ = json.Unmarshal(out[1].Content, &writeResult)

	if !strings.HasPrefix(editResult, "✅ edit:") {
		t.Fatalf("edit should get success summary, got %q", editResult)
	}
	if !strings.HasPrefix(writeResult, "❌ write:") {
		t.Fatalf("write with error should get error summary, got %q", writeResult)
	}
}

func TestCompressToolResultsSmart_WriteToolsGetStatusSummary_WithOrientation(t *testing.T) {
	msgs := []provider.ModelMessage{
		{Role: "tool", Name: "notebook", Content: mustJSONStr("saved")},
	}
	cfg := DefaultToolCompressionConfig()
	out := compressToolResultsSmart(msgs, cfg)

	// notebook is both write and orientation → orientation wins, skipped.
	var result string
	_ = json.Unmarshal(out[0].Content, &result)
	if result != "saved" {
		t.Fatalf("notebook is orientation tool, should be preserved, got %q", result)
	}
}

func TestCompressToolResultsSmart_ReadWindowPreservesRecent(t *testing.T) {
	msgs := []provider.ModelMessage{
		{Role: "tool", Name: "read", Content: mustJSONStr("early result 1")},
		{Role: "tool", Name: "read", Content: mustJSONStr("early result 2")},
		{Role: "tool", Name: "read", Content: mustJSONStr("early result 3")},
		{Role: "tool", Name: "read", Content: mustJSONStr("recent result")},
	}
	cfg := DefaultToolCompressionConfig()
	cfg.ReadKeepWindow = 2
	out := compressToolResultsSmart(msgs, cfg)

	// First read tool should be compressed (outside window of 2).
	var first string
	_ = json.Unmarshal(out[0].Content, &first)
	if !isAlreadyCompressed(first) {
		t.Fatalf("old read result should be compressed, got %q", first)
	}

	// Last read tool should be preserved (within window).
	var last string
	_ = json.Unmarshal(out[3].Content, &last)
	if last != "recent result" {
		t.Fatalf("recent read result should be preserved, got %q", last)
	}
}

func TestCompressToolResultsSmart_LargeReadExceedsThreshold(t *testing.T) {
	largeContent := strings.Repeat("x", 16*1024) // 16KB > 12KB default
	msgs := []provider.ModelMessage{
		{Role: "tool", Name: "read", Content: mustJSONStr(largeContent)},
	}
	cfg := DefaultToolCompressionConfig()
	cfg.ReadKeepWindow = 10 // large window, but size threshold should trigger
	out := compressToolResultsSmart(msgs, cfg)

	var result string
	_ = json.Unmarshal(out[0].Content, &result)
	if !isAlreadyCompressed(result) {
		t.Fatalf("large read result should be compressed by size threshold, got len=%d", len(result))
	}
}

func TestCompressToolResultsSmart_OrientationToolsSkipped(t *testing.T) {
	orientationContent := "project overview content here"
	msgs := []provider.ModelMessage{
		{Role: "tool", Name: "project_context", Content: mustJSONStr(orientationContent)},
		{Role: "tool", Name: "doc_retrieve", Content: mustJSONStr("doc content")},
	}
	cfg := DefaultToolCompressionConfig()
	cfg.ReadKeepWindow = 0 // would compress everything if not skipped
	out := compressToolResultsSmart(msgs, cfg)

	var result string
	_ = json.Unmarshal(out[0].Content, &result)
	if result != orientationContent {
		t.Fatalf("orientation tool should not be compressed, got %q", result)
	}
}

func TestCompressToolResultsSmart_MixedToolTypes(t *testing.T) {
	msgs := []provider.ModelMessage{
		{Role: "tool", Name: "edit", Content: mustJSONStr("modified")},
		{Role: "tool", Name: "read", Content: mustJSONStr("file content")},
		{Role: "tool", Name: "bash", Content: mustJSONStr("output")},
		{Role: "tool", Name: "submit_plan", Content: mustJSONStr("plan submitted")},
	}
	cfg := DefaultToolCompressionConfig()
	cfg.ReadKeepWindow = 10
	out := compressToolResultsSmart(msgs, cfg)

	// edit → compressed to status
	var editResult string
	_ = json.Unmarshal(out[0].Content, &editResult)
	if !strings.HasPrefix(editResult, "✅ edit:") {
		t.Fatalf("edit should be status summary, got %q", editResult)
	}

	// read → preserved (within window)
	var readResult string
	_ = json.Unmarshal(out[1].Content, &readResult)
	if readResult != "file content" {
		t.Fatalf("read should be preserved, got %q", readResult)
	}

	// bash → preserved (within window)
	var bashResult string
	_ = json.Unmarshal(out[2].Content, &bashResult)
	if bashResult != "output" {
		t.Fatalf("bash should be preserved, got %q", bashResult)
	}

	// submit_plan → compressed to status (write tool, not orientation)
	var planResult string
	_ = json.Unmarshal(out[3].Content, &planResult)
	if !strings.HasPrefix(planResult, "✅ submit_plan:") {
		t.Fatalf("submit_plan should be status summary, got %q", planResult)
	}
}

func TestIsAlreadyCompressed(t *testing.T) {
	if !isAlreadyCompressed("[较早的 read 结果已省略]") {
		t.Fatal("should detect [较早的] prefix")
	}
	if !isAlreadyCompressed("[当前 tool 结果已压缩]") {
		t.Fatal("should detect [当前] prefix")
	}
	if !isAlreadyCompressed("[read: omitted — re-call to refresh]") {
		t.Fatal("should detect omitted template")
	}
	if !isAlreadyCompressed("✅ edit: ok") {
		t.Fatal("should detect write success summary")
	}
	if !isAlreadyCompressed("⚠️ edit: Warning: overwritten") {
		t.Fatal("should detect write warn summary")
	}
	if isAlreadyCompressed("normal content") {
		t.Fatal("should not detect normal content as compressed")
	}
}

func TestSummarizeWriteToolResult_Success(t *testing.T) {
	summary := summarizeWriteToolResult("edit", "File saved successfully", 200)
	if summary != "✅ edit: ok" {
		t.Fatalf("expected ✅ edit: ok, got %q", summary)
	}
}

func TestSummarizeWriteToolResult_Error(t *testing.T) {
	summary := summarizeWriteToolResult("write", "Error: file not found", 200)
	if !strings.HasPrefix(summary, "❌ write:") {
		t.Fatalf("expected error prefix, got %q", summary)
	}
}

func TestSummarizeWriteToolResult_Warn(t *testing.T) {
	summary := summarizeWriteToolResult("edit", "Warning: file exists, overwritten", 200)
	if !strings.HasPrefix(summary, "⚠️ edit:") {
		t.Fatalf("expected warn prefix, got %q", summary)
	}
	if !strings.Contains(summary, "Warning: file exists, overwritten") {
		t.Fatalf("warn content must be preserved, got %q", summary)
	}
	zh := summarizeWriteToolResult("write", "警告：路径已存在，已覆盖", 200)
	if !strings.HasPrefix(zh, "⚠️ write:") || !strings.Contains(zh, "警告") {
		t.Fatalf("expected Chinese warn preserved, got %q", zh)
	}
	// Error takes priority when both markers are present.
	both := summarizeWriteToolResult("write", "Warning: partial; Error: disk full", 200)
	if !strings.HasPrefix(both, "❌ write:") {
		t.Fatalf("error should win over warn, got %q", both)
	}
}

func TestSummarizeWriteToolResult_Empty(t *testing.T) {
	summary := summarizeWriteToolResult("edit", "", 200)
	if summary != "✅ edit: ok" {
		t.Fatalf("expected ✅ edit: ok for empty content, got %q", summary)
	}
}

func TestSummarizeStaleToolResult_StructuredExtraction(t *testing.T) {
	// read：保留行数与头尾片段。
	read := summarizeStaleToolResult("read", "line1\nline2\nline3")
	if !strings.Contains(read, "共 3 行") || !strings.Contains(read, "line1") || !strings.Contains(read, "line3") {
		t.Fatalf("read summary should keep line count and edge excerpt, got %q", read)
	}
	// grep：保留匹配数与前几条匹配。
	grep := summarizeStaleToolResult("grep", "a.go:1:x\n\nb.go:2:y\nc.go:3:z")
	if !strings.Contains(grep, "3 条匹配") || !strings.Contains(grep, "a.go:1") {
		t.Fatalf("grep summary should keep match count and leading matches, got %q", grep)
	}
	// glob：保留路径数与前几个路径。
	glob := summarizeStaleToolResult("glob", "src/a.go\nsrc/b.go")
	if !strings.Contains(glob, "2 个路径") || !strings.Contains(glob, "src/a.go") {
		t.Fatalf("glob summary should keep path count and leading paths, got %q", glob)
	}
	// bash：保留字节数与头尾。
	bash := summarizeStaleToolResult("bash", strings.Repeat("x", 50) + "\n" + strings.Repeat("y", 50))
	if !strings.Contains(bash, "101 字节") || !strings.Contains(bash, "结尾") {
		t.Fatalf("bash summary should keep byte count and tail excerpt, got %q", bash)
	}
	// 默认工具：字节数 + 首行。
	other := summarizeStaleToolResult("custom_tool", "hello world\nmore")
	if !strings.Contains(other, "16 字节") || !strings.Contains(other, "hello world") {
		t.Fatalf("default summary should keep byte count and head excerpt, got %q", other)
	}
	// 空内容：退回占位符。
	empty := summarizeStaleToolResult("read", "   ")
	if empty != "[read: omitted — re-call to refresh]" {
		t.Fatalf("empty content should fall back to placeholder, got %q", empty)
	}
	// 幂等：摘要必须能被 isAlreadyCompressed 识别，防止重复压缩。
	for _, s := range []string{read, grep, glob, bash, other, empty} {
		if !isAlreadyCompressed(s) {
			t.Fatalf("compressed summary must be recognized by isAlreadyCompressed, got %q", s)
		}
	}
	// UTF-8 安全：多字节字符截断不切碎 rune。
	long := strings.Repeat("中", 100)
	head := summarizeStaleToolResult("read", long)
	if strings.Contains(head, "\uFFFD") {
		t.Fatalf("excerpt must not split UTF-8 runes, got %q", head)
	}
}

func TestInjectSessionContextAsTrailing(t *testing.T) {
	msgs := []provider.ModelMessage{
		{Role: "user", Content: mustJSONStr("hello")},
		{Role: "assistant", Content: mustJSONStr("hi")},
	}
	out, injected := injectSessionContextAsTrailing(msgs, "prior summary")
	if !injected {
		t.Fatal("expected injection")
	}
	if len(out) != 3 || out[2].Role != "user" {
		t.Fatalf("expected appended trailing user message, got %d messages", len(out))
	}
	// The original messages must stay byte-identical (prefix cache).
	if string(out[0].Content) != string(msgs[0].Content) || string(out[1].Content) != string(msgs[1].Content) {
		t.Fatalf("prefix messages must not be rewritten")
	}
	var text string
	_ = json.Unmarshal(out[2].Content, &text)
	if !strings.Contains(text, sessionContextHeader) || !strings.Contains(text, "prior summary") {
		t.Fatalf("expected session context in trailing message, got %q", text)
	}
	// Idempotent: a second injection replaces the tail instead of appending again,
	// and picks up the new summary.
	out2, injected2 := injectSessionContextAsTrailing(out, "other")
	if !injected2 || len(out2) != 3 {
		t.Fatalf("expected in-place refresh, got %d messages (injected=%v)", len(out2), injected2)
	}
	var text2 string
	_ = json.Unmarshal(out2[2].Content, &text2)
	if !strings.Contains(text2, "other") {
		t.Fatalf("trailing message should carry the new summary, got %q", text2)
	}
	// Empty summary → untouched.
	out3, injected3 := injectSessionContextAsTrailing(msgs, "  ")
	if injected3 || len(out3) != len(msgs) {
		t.Fatalf("empty summary must not inject, got %d messages (injected=%v)", len(out3), injected3)
	}
}

func TestApplyToolResultCompression_DropsOriginal(t *testing.T) {
	out := "header line\nmiddle secret line\nfooter line"
	data, _ := json.Marshal(session.ToolPartData{
		Tool:   "read",
		CallID: "c1",
		State: session.ToolState{
			Status: session.ToolCompleted,
			Output: &out,
		},
	})
	msgs := []*session.MessageWithParts{{
		Info: session.MessageInfo{Role: session.RoleUser},
		Parts: []session.Part{{
			ID:   "p1",
			Type: session.PartTool,
			Data: data,
		}},
	}}
	// Force compress via window=0
	cfg := DefaultToolCompressionConfig()
	cfg.ReadKeepWindow = 0
	updated := ApplyToolResultCompression(msgs, cfg)
	if len(updated) != 1 {
		t.Fatalf("expected 1 updated part, got %d", len(updated))
	}
	var td session.ToolPartData
	_ = json.Unmarshal(updated[0].Data, &td)
	if td.State.Output == nil || !isAlreadyCompressed(*td.State.Output) {
		t.Fatalf("Output should be compressed summary, got %v", td.State.Output)
	}
	// 入库即压缩后内容：完整原文不再保留（中间行必须消失）。
	if strings.Contains(*td.State.Output, "middle secret line") {
		t.Fatalf("original output must not be persisted: %q", *td.State.Output)
	}
	// 结构化抽取：read 摘要保留行数与头尾片段。
	if !strings.Contains(*td.State.Output, "共 3 行") || !strings.Contains(*td.State.Output, "header line") {
		t.Fatalf("read summary should keep line count and edge excerpt, got %q", *td.State.Output)
	}
}

func TestFormatToolSchemaForL0(t *testing.T) {
	tools := []provider.ToolDefinition{
		{Name: "read", Description: "long desc"},
		{Name: "bash", Description: "long bash"},
	}
	s := formatToolSchemaForL0(tools)
	if !strings.Contains(s, "## Available Tools") || !strings.Contains(s, "- bash") || !strings.Contains(s, "- read") {
		t.Fatalf("unexpected schema block: %q", s)
	}
}

// ── reasoning_content 历史回传 ────────────────────────────────────────────────

// TestConvertMessages_ReasoningReplay 回归：assistant 消息的思考内容必须随历史
// 回传（MiMo/DeepSeek 系多轮重放要求 reasoning_content，缺失会 400 或推理被
// 重写进正文）；user 消息不回填。
func TestConvertMessages_ReasoningReplay(t *testing.T) {
	msgs := []*session.MessageWithParts{
		{Info: session.MessageInfo{Role: session.RoleUser}, Parts: []session.Part{
			{Type: session.PartText, Data: jsonTextPart("问题")},
		}},
		{Info: session.MessageInfo{Role: session.RoleAssistant}, Parts: []session.Part{
			{Type: session.PartReasoning, Data: jsonReasoningPart("先想想步骤")},
			{Type: session.PartText, Data: jsonTextPart("答案")},
		}},
	}
	out := convertMessages(msgs, messageConvertOpts{})
	if len(out) != 2 {
		t.Fatalf("got %d messages, want 2", len(out))
	}
	if out[0].Reasoning != "" {
		t.Fatalf("user message must not carry reasoning: %q", out[0].Reasoning)
	}
	if out[1].Reasoning != "先想想步骤" {
		t.Fatalf("assistant reasoning = %q, want %q", out[1].Reasoning, "先想想步骤")
	}
}

// TestMergeConsecutiveAssistantMessages_MergesReasoning：合并相邻 assistant
// 消息时思考内容一并拼接，不得丢失（reasoning_content 回传链路依赖）。
func TestMergeConsecutiveAssistantMessages_MergesReasoning(t *testing.T) {
	msgs := []provider.ModelMessage{
		{Role: "assistant", Reasoning: "思考一"},
		{Role: "assistant", Reasoning: "思考二"},
	}
	merged := mergeConsecutiveAssistantMessages(msgs)
	if len(merged) != 1 {
		t.Fatalf("got %d merged messages, want 1", len(merged))
	}
	if merged[0].Reasoning != "思考一\n思考二" {
		t.Fatalf("merged reasoning = %q", merged[0].Reasoning)
	}
}

// TestConvertMessages_ReasoningByteStable 回归：历史回传的转义改写已移除
// （转义/实体在传输管道中会被解码回原形、不可靠，且工具参数路径无法覆盖），
// 思考文本必须字节保真回传——工具调用样标签、普通标签、反引号一律原样，
// KV cache 前缀稳定。
func TestConvertMessages_ReasoningByteStable(t *testing.T) {
	lt := string(rune(60))                       // "<"，用码点拼接避免源码字面标签头
	fence := strings.Repeat(string(rune(96)), 3) // 三反引号
	msgs := []*session.MessageWithParts{
		{Info: session.MessageInfo{Role: session.RoleUser}, Parts: []session.Part{
			{Type: session.PartText, Data: jsonTextPart("问题")},
		}},
		{Info: session.MessageInfo{Role: session.RoleAssistant}, Parts: []session.Part{
			{Type: session.PartReasoning, Data: jsonReasoningPart("先想 " + lt + "tool_call 形态结束，还有 " + lt + "div> 与 " + fence)},
			{Type: session.PartText, Data: jsonTextPart("答案")},
		}},
	}
	out := convertMessages(msgs, messageConvertOpts{})
	if len(out) != 2 {
		t.Fatalf("got %d messages, want 2", len(out))
	}
	r := out[1].Reasoning
	want := "先想 " + lt + "tool_call 形态结束，还有 " + lt + "div> 与 " + fence
	if r != want {
		t.Fatalf("reasoning 回传不保真:\n got %q\nwant %q", r, want)
	}
}

func TestFormatMemorySessionSummaryFlattensInternalDivider(t *testing.T) {
	got := formatMemorySessionSummary("MEMORY body\n\n---\n\n## 项目定向\n\norient")
	if strings.Contains(got, "\n\n---\n\n") {
		t.Fatalf("memory block must not contain a section divider: %q", got)
	}
	if !strings.Contains(got, "MEMORY body") || !strings.Contains(got, "orient") {
		t.Fatalf("memory content lost: %q", got)
	}
}

func TestStripMemoryFromL1_MemoryWithInternalDivider(t *testing.T) {
	// The memory block embeds MEMORY.md + orientation + agentic memory, any of
	// which may contain its own "---" divider. It must stay one L1 section so
	// the volatile pieces are not misread as the compaction checkpoint.
	mem := "## MEMORY.md（项目长期记忆）\n\nmemory body\n\n---\n\n## 项目定向\n\n- 文档索引: 1\n\ngraph facts\n\n### Last Question\nq1"
	l1 := composeL1Summary(mem, "checkpoint")
	m, c := stripMemoryFromL1(l1)
	if c != "checkpoint" {
		t.Fatalf("compaction part polluted: %q", c)
	}
	if !strings.Contains(m, "项目定向") || !strings.Contains(m, "Last Question") {
		t.Fatalf("memory part truncated: %q", m)
	}
}

func TestStripEphemeralL1Blocks(t *testing.T) {
	memBlock := composeL1Summary("## MEMORY.md（项目长期记忆）\n\nbody\n\n---\n\n## 项目定向\n\norient", "")
	l1 := "## 历史对话摘要\n\nfb\n\n---\n\n" +
		"## 任务与待办\n\n### 进度\n\np\n\n---\n\n" +
		"## 上次会话摘要\n\nprev\n\n---\n\n" +
		"## 历史任务摘要\n\nrecent\n\n---\n\n" +
		memBlock + "\n\n---\n\n" +
		"## 已压缩的对话历史（AI 生成的摘要）\n\ncheckpoint"
	got := stripEphemeralL1Blocks(l1)
	want := "## 已压缩的对话历史（AI 生成的摘要）\n\ncheckpoint"
	if got != want {
		t.Fatalf("unexpected stable checkpoint: %q", got)
	}
	if got := stripEphemeralL1Blocks(memBlock); got != "" {
		t.Fatalf("memory-only L1 must strip to empty, got %q", got)
	}
}

func TestStablePrefixHashIgnoresEphemeralTaskBlock(t *testing.T) {
	tools := []provider.ToolDefinition{{Name: "read", Description: "read a file"}}
	l1a := "## 任务与待办\n\n### 进度\n\nstep 1\n\n---\n\n" + composeL1Summary("graph facts", "checkpoint")
	l1b := "## 任务与待办\n\n### 进度\n\nstep 2 changed\n\n---\n\n" + composeL1Summary("graph facts changed\n\n### Last Question\nq2", "checkpoint")
	sa := ComputeStablePrefixSnapshot("L0", l1a, tools, 1, "")
	sb := ComputeStablePrefixSnapshot("L0", l1b, tools, 1, sa.Hash)
	if sa.Hash != sb.Hash || sb.PrefixHashChanged {
		t.Fatalf("ephemeral blocks must not flip prefix hash: %s vs %s", sa.Hash, sb.Hash)
	}
}

// 模型写的 progress/摘要可能带 markdown 水平线（"\n\n---\n\n"），组装 L1 时
// 必须折叠掉，否则 stripEphemeralL1Blocks 会切碎块体，把块内残留当成稳定
// checkpoint（污染持久化摘要并每步误报 PrefixHashChanged）。
func TestTaskBlockHorizontalRuleDoesNotPolluteCheckpoint(t *testing.T) {
	checkpoint := "## 已压缩的对话历史（AI 生成的摘要）\n\ncheckpoint"
	l1a := flattenL1Section(taskBlocks("- 已完成 A\n\n---\n\n- 下一步 B", nil)) + "\n\n---\n\n" + checkpoint
	l1b := flattenL1Section(taskBlocks("- 已完成 A\n\n---\n\n- 下一步 C", nil)) + "\n\n---\n\n" + checkpoint
	if got := stripEphemeralL1Blocks(l1a); got != checkpoint {
		t.Fatalf("task block leaked into checkpoint: %q", got)
	}
	if !strings.Contains(l1a, "- 下一步 B") {
		t.Fatalf("progress body was dropped instead of flattened: %q", l1a)
	}
	tools := []provider.ToolDefinition{{Name: "read", Description: "read a file"}}
	sa := ComputeStablePrefixSnapshot("L0", l1a, tools, 1, "")
	sb := ComputeStablePrefixSnapshot("L0", l1b, tools, 1, sa.Hash)
	if sa.Hash != sb.Hash || sb.PrefixHashChanged {
		t.Fatalf("progress horizontal rule must not flip prefix hash: %s vs %s", sa.Hash, sb.Hash)
	}
}

// 其余 per-step 块（上次会话摘要 / 历史任务摘要 / 历史对话摘要）同理。
func TestEphemeralBlocksWithHorizontalRulesStripCleanly(t *testing.T) {
	body := "前半段\n\n---\n\n后半段"
	l1 := "## 历史对话摘要\n\n" + flattenL1Section(body) + "\n\n---\n\n" +
		"## 上次会话摘要\n\n" + flattenL1Section(body) + "\n\n---\n\n" +
		"## 历史任务摘要\n\n" + flattenL1Section(body) + "\n\n---\n\n" +
		"## 已压缩的对话历史（AI 生成的摘要）\n\ncheckpoint"
	if got := stripEphemeralL1Blocks(l1); got != "## 已压缩的对话历史（AI 生成的摘要）\n\ncheckpoint" {
		t.Fatalf("ephemeral block leaked into checkpoint: %q", got)
	}
}

func TestInjectSessionContextAsTrailing_UserMessageWithHeaderNotOverwritten(t *testing.T) {
	orig := "请看这段日志：\n## Session Context\nfoo"
	msgs := []provider.ModelMessage{{Role: "user", Content: mustJSONStr(orig)}}
	out, injected := injectSessionContextAsTrailing(msgs, "summary")
	if !injected || len(out) != 2 {
		t.Fatalf("expected appended context, got %d messages (injected=%v)", len(out), injected)
	}
	if string(out[0].Content) != string(msgs[0].Content) {
		t.Fatalf("user message must not be overwritten, got %s", out[0].Content)
	}
}

func TestSplitSessionContextByVolatility(t *testing.T) {
	task := taskBlockTitle + "\n\n### 进度\n- 步骤 A"
	stable := "## Agentic Memory Context\n\nmemory body"
	checkpoint := "## 已压缩的对话历史（AI 生成的摘要）\n\ncheckpoint"
	l1 := task + "\n\n---\n\n" + stable + "\n\n---\n\n" + checkpoint

	gotStable, gotVolatile := splitSessionContextByVolatility(l1)
	if gotVolatile != task {
		t.Fatalf("volatile = %q, want the task block %q", gotVolatile, task)
	}
	if want := stable + "\n\n---\n\n" + checkpoint; gotStable != want {
		t.Fatalf("stable = %q, want %q", gotStable, want)
	}
	// 空输入 → 双空。
	if s, v := splitSessionContextByVolatility("  "); s != "" || v != "" {
		t.Fatalf("empty summary must split to empty, got %q/%q", s, v)
	}
	// 无任务块 → 全部归 stable（尾部为空，不产生易变尾消息）。
	if s, v := splitSessionContextByVolatility(stable); s != stable || v != "" {
		t.Fatalf("summary without task block: stable=%q volatile=%q", s, v)
	}
}

func TestInjectStableSessionContextIntoFirstUser(t *testing.T) {
	msgs := []provider.ModelMessage{
		{Role: "user", Content: mustJSONStr("原始输入")},
		{Role: "assistant", Content: mustJSONStr("hi")},
	}
	out, ok := injectStableSessionContextIntoFirstUser(msgs, "stable block")
	if !ok || len(out) != 2 {
		t.Fatalf("expected injection, got ok=%v len=%d", ok, len(out))
	}
	var text string
	_ = json.Unmarshal(out[0].Content, &text)
	if !strings.HasPrefix(text, "原始输入") || !strings.Contains(text, stableContextMarker+"stable block") {
		t.Fatalf("stable block not appended: %q", text)
	}
	if string(out[1].Content) != string(msgs[1].Content) {
		t.Fatal("assistant message must not be rewritten")
	}
	// 幂等刷新：marker 不堆叠，用户原文前缀字节不变。
	out2, ok2 := injectStableSessionContextIntoFirstUser(out, "updated block")
	if !ok2 || len(out2) != 2 {
		t.Fatalf("expected refresh, got ok=%v len=%d", ok2, len(out2))
	}
	var text2 string
	_ = json.Unmarshal(out2[0].Content, &text2)
	if strings.Count(text2, stableContextMarker) != 1 {
		t.Fatalf("marker must not stack on refresh: %q", text2)
	}
	if !strings.Contains(text2, "updated block") || strings.Contains(text2, "stable block") {
		t.Fatalf("refresh must replace the appended part: %q", text2)
	}
	if !strings.HasPrefix(text2, "原始输入") {
		t.Fatalf("original text prefix changed: %q", text2)
	}
	// 空 stable → 不注入。
	if out3, ok3 := injectStableSessionContextIntoFirstUser(msgs, " "); ok3 || len(out3) != 2 {
		t.Fatalf("empty stable must not inject, got ok=%v len=%d", ok3, len(out3))
	}
	// 无 user 消息 → 返回 false，由调用方折叠进尾部。
	noUser := []provider.ModelMessage{{Role: "assistant", Content: mustJSONStr("hi")}}
	if out4, ok4 := injectStableSessionContextIntoFirstUser(noUser, "stable"); ok4 || len(out4) != 1 {
		t.Fatalf("expected false with no user message, got ok=%v len=%d", ok4, len(out4))
	}
}

// 关键回归：任务与待办每步变化时，第一条 user 的稳定前缀字节不变（前缀缓存
// 不塌），易变块只出现在尾部消息里。
func TestLayeredSessionContext_PrefixStableAcrossTodoEdits(t *testing.T) {
	stable := "## Agentic Memory Context\n\nmemory body\n\n---\n\n## 已压缩的对话历史（AI 生成的摘要）\n\ncheckpoint"
	taskA := taskBlockTitle + "\n\n### 未完成事项\n- [x] itm_1 已完成"
	taskB := taskBlockTitle + "\n\n### 未完成事项\n- [x] itm_1 已完成\n- [todo] itm_2 新增"
	base := []provider.ModelMessage{{Role: "user", Content: mustJSONStr("真实用户输入")}}

	build := func(task string) []provider.ModelMessage {
		summary := task + "\n\n---\n\n" + stable
		s, v := splitSessionContextByVolatility(summary)
		if s != stable || v != task {
			t.Fatalf("split mismatch: stable=%q volatile=%q", s, v)
		}
		m, _ := injectStableSessionContextIntoFirstUser(base, s)
		m, hasTail := injectSessionContextAsTrailing(m, v)
		if !hasTail {
			t.Fatal("expected trailing message for the task block")
		}
		return m
	}
	ma, mb := build(taskA), build(taskB)
	if string(ma[0].Content) != string(mb[0].Content) {
		t.Fatalf("first user message must stay byte-identical across todo edits:\nA=%s\nB=%s", ma[0].Content, mb[0].Content)
	}
	if strings.Contains(string(mb[0].Content), "itm_2") {
		t.Fatal("volatile task block must not leak into the first user message")
	}
	var tailA, tailB string
	_ = json.Unmarshal(ma[len(ma)-1].Content, &tailA)
	_ = json.Unmarshal(mb[len(mb)-1].Content, &tailB)
	if !strings.Contains(tailA, "itm_1") || !strings.Contains(tailB, "itm_2") {
		t.Fatalf("tail must carry the task block: A=%q B=%q", tailA, tailB)
	}
}
