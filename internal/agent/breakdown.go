package agent

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/session"
)

// TaskDefinition represents a single task parsed from the breakdown agent's JSON output.
type TaskDefinition struct {
	Title        string `json:"title"`
	Description  string `json:"description"`
	Dependencies []int  `json:"dependencies"`
	Effort       string `json:"effort"`
	Complexity   string `json:"complexity"`
	OrderIndex   int    `json:"orderIndex"`
}

// BreakdownPrompt constructs the user message for the breakdown agent.
func BreakdownPrompt(draftContent string, messages []*session.MessageWithParts, archivePaths []string) string {
	var b strings.Builder

	if len(archivePaths) > 0 {
		b.WriteString("本项目已完成的计划归档于：\n\n")
		for _, path := range archivePaths {
			b.WriteString(fmt.Sprintf("- %s\n", path))
		}
		b.WriteString("\n如需了解过往决策或已实现内容，可阅读上述归档。\n\n")
	}

	finalSummary := strings.TrimSpace(draftContent)
	if finalSummary == "" {
		finalSummary, _ = extractFinalSummary(messages)
	}

	if finalSummary != "" {
		b.WriteString("=== 最终确认计划 ===\n")
		b.WriteString("这是用户批准的标准计划，请作为任务分解的唯一依据。\n\n")
		b.WriteString(finalSummary)
		b.WriteString("\n=== 计划结束 ===\n\n")
	}

	b.WriteString("## 任务分解规则\n\n")

	b.WriteString("粒度：每个任务应能在一次专注工作中完成（约数小时）。" +
		"不要过度拆分——通常 3 到 10 个任务即可。将琐碎步骤合并到自然的父任务中。\n\n")

	b.WriteString("描述质量：每个任务描述必须可直接实现。需包含：\n" +
		"- 要创建或修改的确切文件路径\n" +
		"- 要添加或更改的函数/类型/接口名称\n" +
		"- 需遵循的模式与约定（引用相关现有代码）\n" +
		"- 需考虑的错误处理与边界情况\n" +
		"开发者应能仅凭描述实现任务，无需重读计划。\n\n")

	b.WriteString("依赖规则：每个任务最多依赖 1 个其他任务。" +
		"设计严格线性链（A→B→C）。" +
		"不允许扇入（A,B→C）。" +
		"若任务逻辑上依赖多个前置任务，请先将前置任务合并为一个任务。\n\n")

	b.WriteString("文件归属规则：并行任务（彼此无依赖）不得编辑相同文件。" +
		"每个文件应仅由一个并行工作流拥有。" +
		"若两个任务需修改同一文件，请添加依赖使其顺序执行。" +
		"为每个任务列出将修改的文件——若同一文件出现在两个并行任务中，" +
		"请让一个任务依赖另一个，以避免分支合并时冲突。\n\n")

	b.WriteString("请调用 submit_task_breakdown 工具提交完整任务数组。不要输出原始 JSON——请使用工具。")

	return b.String()
}

// extractFinalSummary separates the last assistant text message (the canonical
// final plan written at lock time) from the rest of the conversation messages.
func extractFinalSummary(messages []*session.MessageWithParts) (summary string, rest []*session.MessageWithParts) {
	for i := len(messages) - 1; i >= 0; i-- {
		msg := messages[i]
		if msg.Info.Role != session.RoleAssistant {
			continue
		}
		for _, part := range msg.Parts {
			if part.Type != session.PartText {
				continue
			}
			var data session.TextPartData
			if err := json.Unmarshal(part.Data, &data); err == nil && strings.TrimSpace(data.Text) != "" {
				return data.Text, messages[:i]
			}
		}
	}
	return "", messages
}

// extractJSONArray finds the first '[' in s and returns the substring up to and
// including its balanced closing ']', respecting JSON string escaping. This
// avoids the over-match problem of a greedy `\[.*\]` regex, which would extend
// to the last ']' in the entire string and produce invalid JSON when the LLM
// appends trailing text containing brackets.
func extractJSONArray(s string) string {
	start := strings.IndexByte(s, '[')
	if start < 0 {
		return ""
	}
	depth := 0
	inString := false
	escaped := false
	for i := start; i < len(s); i++ {
		c := s[i]
		if escaped {
			escaped = false
			continue
		}
		if c == '\\' && inString {
			escaped = true
			continue
		}
		if c == '"' {
			inString = !inString
			continue
		}
		if inString {
			continue
		}
		switch c {
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return s[start : i+1]
			}
		}
	}
	return ""
}

// ParseTasks extracts and parses the task definitions from the breakdown agent's response text.
// It handles cases where the LLM wraps the JSON in markdown code fences or adds preamble.
func ParseTasks(text string) ([]TaskDefinition, error) {
	cleaned := strings.TrimSpace(text)

	// Remove ```json ... ``` wrapping
	if strings.HasPrefix(cleaned, "```") {
		idx := strings.Index(cleaned[3:], "\n")
		if idx >= 0 {
			cleaned = cleaned[3+idx+1:]
		}
		closingIdx := strings.LastIndex(cleaned, "```")
		if closingIdx >= 0 {
			cleaned = cleaned[:closingIdx]
		}
		cleaned = strings.TrimSpace(cleaned)
	}

	// Find the JSON array in the text
	match := extractJSONArray(cleaned)
	if match == "" {
		return nil, fmt.Errorf("no JSON array found in breakdown response")
	}

	// LLMs sometimes emit invalid JSON escape sequences (e.g. \` inside strings).
	// Strip backslashes before characters that aren't valid JSON escapes.
	match = sanitizeInvalidEscapes(match)

	var tasks []TaskDefinition
	if err := json.Unmarshal([]byte(match), &tasks); err != nil {
		return nil, fmt.Errorf("parse task definitions: %w", err)
	}

	// Validate and set defaults
	for i := range tasks {
		if tasks[i].Effort == "" {
			tasks[i].Effort = "M"
		}
		if tasks[i].Complexity == "" {
			tasks[i].Complexity = "medium"
		}
		if tasks[i].OrderIndex == 0 && i > 0 {
			tasks[i].OrderIndex = i
		}
		if tasks[i].Dependencies == nil {
			tasks[i].Dependencies = []int{}
		}
	}

	return tasks, nil
}

// sanitizeInvalidEscapes removes backslash escapes before characters that are
// not valid JSON escape sequences. LLMs sometimes emit strings like \` or \'
// inside JSON values, which Go's json.Unmarshal rejects.
func sanitizeInvalidEscapes(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			next := s[i+1]
			switch next {
			case '"', '\\', '/', 'b', 'f', 'n', 'r', 't', 'u':
				b.WriteByte('\\')
				b.WriteByte(next)
			default:
				// Drop the backslash — e.g. \` becomes `
				b.WriteByte(next)
			}
			i++
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
