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

// UnmarshalJSON accepts numeric fields in either JSON number or quoted-string
// form: models frequently quote numbers ("1") despite the schema, and plain
// int fields reject those payloads outright.
func (t *TaskDefinition) UnmarshalJSON(data []byte) error {
	var raw struct {
		Title        string        `json:"title"`
		Description  string        `json:"description"`
		Dependencies []json.Number `json:"dependencies"`
		Effort       string        `json:"effort"`
		Complexity   string        `json:"complexity"`
		OrderIndex   json.Number   `json:"orderIndex"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	t.Title = raw.Title
	t.Description = raw.Description
	t.Effort = raw.Effort
	t.Complexity = raw.Complexity
	t.OrderIndex = jsonNumberToInt(raw.OrderIndex)
	if raw.Dependencies != nil {
		t.Dependencies = make([]int, len(raw.Dependencies))
		for i, d := range raw.Dependencies {
			t.Dependencies[i] = jsonNumberToInt(d)
		}
	}
	return nil
}

func jsonNumberToInt(n json.Number) int {
	if v, err := n.Int64(); err == nil {
		return int(v)
	}
	if v, err := n.Float64(); err == nil {
		return int(v)
	}
	return 0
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
		finalSummary = excerptPlanDraft(finalSummary)
		b.WriteString("=== 最终确认计划 ===\n")
		b.WriteString("这是用户批准的标准计划，请作为任务分解的唯一依据。\n\n")
		b.WriteString(finalSummary)
		b.WriteString("\n=== 计划结束 ===\n\n")
	}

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

	// Remove ```json ... ``` wrapping. 闭合围栏只在末尾剥离：用 LastIndex 找闭合
	// 时，若 JSON 字符串内容里含 ```（如任务描述里的代码示例），会把 JSON 截断。
	if strings.HasPrefix(cleaned, "```") {
		idx := strings.Index(cleaned[3:], "\n")
		if idx >= 0 {
			cleaned = cleaned[3+idx+1:]
		}
		if trimmed := strings.TrimRight(cleaned, " \t\r\n"); strings.HasSuffix(trimmed, "```") {
			cleaned = strings.TrimRight(trimmed[:len(trimmed)-3], " \t\r\n")
		}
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
