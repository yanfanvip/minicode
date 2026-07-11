package agent

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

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

func TestCompressStaleToolResults(t *testing.T) {
	full := strings.Repeat("x", 500)
	msgs := []provider.ModelMessage{
		{Role: "tool", Name: "read", Content: mustJSONStr(full)},
		{Role: "tool", Name: "grep", Content: mustJSONStr(full)},
		{Role: "tool", Name: "read", Content: mustJSONStr(full)},
		{Role: "tool", Name: "read", Content: mustJSONStr(full)},
	}
	out := compressStaleToolResults(msgs, 2)
	if len(out) != 4 {
		t.Fatalf("expected 4 messages, got %d", len(out))
	}
	var first string
	_ = json.Unmarshal(out[0].Content, &first)
	if !strings.Contains(first, "已省略") {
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
	compressed := "[较早的 read 结果已省略 — 共 1 行，首行: test]"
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
		{Role: "tool", Name: "save_insight", Content: mustJSONStr("saved")},
	}
	cfg := DefaultToolCompressionConfig()
	out := compressToolResultsSmart(msgs, cfg)

	// save_insight is both write and orientation → orientation wins, skipped.
	var result string
	_ = json.Unmarshal(out[0].Content, &result)
	if result != "saved" {
		t.Fatalf("save_insight is orientation tool, should be preserved, got %q", result)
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
	if !strings.Contains(first, "已省略") {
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
	if !strings.Contains(result, "已省略") {
		t.Fatalf("large read result should be compressed by size threshold, got len=%d", len(result))
	}
}

func TestCompressToolResultsSmart_OrientationToolsSkipped(t *testing.T) {
	orientationContent := "project overview content here"
	msgs := []provider.ModelMessage{
		{Role: "tool", Name: "project_overview", Content: mustJSONStr(orientationContent)},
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
	if isAlreadyCompressed("normal content") {
		t.Fatal("should not detect normal content as compressed")
	}
}

func TestSummarizeWriteToolResult_Success(t *testing.T) {
	summary := summarizeWriteToolResult("edit", "File saved successfully", 200)
	if !strings.HasPrefix(summary, "✅ edit:") {
		t.Fatalf("expected success prefix, got %q", summary)
	}
}

func TestSummarizeWriteToolResult_Error(t *testing.T) {
	summary := summarizeWriteToolResult("write", "Error: file not found", 200)
	if !strings.HasPrefix(summary, "❌ write:") {
		t.Fatalf("expected error prefix, got %q", summary)
	}
}

func TestSummarizeWriteToolResult_Empty(t *testing.T) {
	summary := summarizeWriteToolResult("bash", "", 200)
	if !strings.Contains(summary, "已执行") {
		t.Fatalf("expected 已执行 for empty content, got %q", summary)
	}
}
