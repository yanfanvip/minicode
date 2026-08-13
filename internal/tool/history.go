package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/session"
)

// HistoryTool lets the LLM query conversation history for the current project.
type HistoryTool struct {
	Store     *session.Store
	IsRunning func(session.SessionID) bool // injected from server.running map
}

// NewHistoryTool creates a HistoryTool. Call SetIsRunning before execution
// to enable the "running" status indicator.
func NewHistoryTool(store *session.Store) *HistoryTool {
	return &HistoryTool{Store: store}
}

// SetIsRunning sets the callback used to check if a session's agent loop is active.
func (t *HistoryTool) SetIsRunning(fn func(session.SessionID) bool) {
	t.IsRunning = fn
}

func (t *HistoryTool) ID() string { return "history" }
func (t *HistoryTool) Description() string {
	return "查询当前工程的历史对话记录。支持列出对话列表、查看历史任务、查看对话详情、按关键词搜索。"
}

func (t *HistoryTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"action": {
				"type": "string",
				"enum": ["task", "list", "detail", "search"],
				"description": "操作类型：task=当前对话历史任务（默认）, list=对话列表, detail=对话详情, search=关键词搜索"
			},
							"session_id": {
					"type": "string",
					"description": "限定对话ID（task/detail/search 可用）。detail 可省略，默认为当前对话；task 默认为当前对话，传空字符串可查询全部对话；search 可省略，默认不限定对话。list 的 ID 见返回的「对话 ID 索引」表。"
				},
			"query": {
				"type": "string",
				"description": "搜索关键词（search 时必填）"
			},
			"cross_session": {
				"type": "boolean",
				"description": "是否跨会话搜索（search 时可选，默认 false）。省略 session_id 且 cross_session=false 时，搜索限定为当前对话。"
			},
										"limit": {
				"type": "integer",
				"description": "返回条数（默认 10，最大 20）"
			}
		}
	}`)
}

func (t *HistoryTool) Execute(ctx context.Context, args json.RawMessage, tctx Context) (Result, error) {
	if t.Store == nil {
		return Result{Title: "历史查询", Output: "会话存储不可用。"}, nil
	}

	var params struct {
		Action       string `json:"action"`
		SessionID    string `json:"session_id"`
		Query        string `json:"query"`
		CrossSession bool   `json:"cross_session"`
		Limit        int    `json:"limit"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return Result{}, err
	}

	directory := tctx.ProjectDir
	if directory == "" {
		directory = tctx.SessionDir
	}

	limit := params.Limit
	if limit <= 0 {
		limit = 10
	}
	if limit > 20 {
		limit = 20
	}

	switch params.Action {
	case "task", "":
		if params.SessionID == "" {
			params.SessionID = string(tctx.SessionID)
		}
		return t.actionTask(directory, params.SessionID, limit, tctx)
	case "list":
		return t.actionList(directory, limit, tctx)
	case "detail":
		if params.SessionID == "" {
			params.SessionID = string(tctx.SessionID)
		}
		return t.actionDetail(session.SessionID(params.SessionID), tctx)
	case "search":
		if params.Query == "" {
			return Result{Title: "历史搜索", Output: "请提供搜索关键词（query 参数）。"}, nil
		}
		sessionID := session.SessionID(params.SessionID)
		if !params.CrossSession && sessionID == "" {
			sessionID = tctx.SessionID
		}
		return t.actionSearch(directory, params.Query, sessionID, limit, tctx)
	default:
		return Result{Title: "历史查询", Output: fmt.Sprintf("未知操作: %s。支持: task, list, detail, search", params.Action)}, nil
	}
}

func (t *HistoryTool) actionList(directory string, limit int, tctx Context) (Result, error) {
	sessions, err := t.Store.ListSessions(directory, limit)
	if err != nil {
		return Result{Title: "对话列表", Output: "查询失败: " + err.Error()}, nil
	}
	if len(sessions) == 0 {
		return Result{Title: "对话列表", Output: "当前工程暂无对话记录。"}, nil
	}

	if t.IsRunning != nil {
		for _, s := range sessions {
			s.Running = t.IsRunning(s.ID)
		}
	}

	var sb strings.Builder
	sb.WriteString("# 对话列表\n\n")
	sb.WriteString("| 标题 | 状态 | 最后活跃 |\n")
	sb.WriteString("|------|------|----------|\n")
	for _, s := range sessions {
		status := "✓ 正常"
		if s.Running {
			status = "⏳ 执行中"
		} else if s.Interrupted {
			status = "⚠ 中断"
		}
		title := s.Title
		if title == "" {
			title = "(无标题)"
		}
		if len(title) > 40 {
			title = title[:40] + "..."
		}
		prefix := ""
		if s.ID == tctx.SessionID {
			prefix = "👉 "
		}
		sb.WriteString(fmt.Sprintf("| %s%s | %s | %s |\n",
			prefix, title, status, formatTime(s.UpdatedAt)))
	}

	sb.WriteString("\n### 对话 ID 索引\n\n")
	sb.WriteString("| 标题 | ID |\n")
	sb.WriteString("|------|----|\n")
	for _, s := range sessions {
		title := s.Title
		if title == "" {
			title = "(无标题)"
		}
		if len(title) > 30 {
			title = title[:30] + "..."
		}
		sb.WriteString(fmt.Sprintf("| %s | `%s` |\n", title, s.ID))
	}

	return Result{Title: "对话列表", Output: sb.String()}, nil
}

func (t *HistoryTool) actionTask(directory string, sessionID string, limit int, tctx Context) (Result, error) {
	sid := session.SessionID(sessionID)
	tasks, err := t.Store.ListUserTasks(directory, sid, limit)
	if err != nil {
		return Result{Title: "历史任务", Output: "查询失败: " + err.Error()}, nil
	}
	if len(tasks) == 0 {
		return Result{Title: "历史任务", Output: "未找到历史任务。"}, nil
	}

	if t.IsRunning != nil {
		for _, tk := range tasks {
			tk.Running = t.IsRunning(tk.SessionID)
		}
	}

	var sb strings.Builder
	sb.WriteString("# 当前对话历史任务\n\n")
	if tctx.SessionID == session.SessionID(sessionID) {
		sb.WriteString("范围: 当前对话\n\n")
	}
	sb.WriteString("| 时间 | 用户输入 | 总结 | 状态 |\n")
	sb.WriteString("|------|----------|------|------|\n")
	for _, tk := range tasks {
		// 任务状态
		var status string
		switch {
		case tk.Running && (tk.Finish == "tool_calls" || tk.Finish == ""):
			status = "⏳ 执行中"
		case tk.Interrupted || tk.Finish == "interrupt" || tk.Finish == "aborted":
			status = "⚠ 中断"
		case tk.Finish == "error":
			status = "✗ 失败"
		case tk.Finish == "tool_calls":
			// Session is not running but last assistant was tool_calls → interrupted
			status = "⚠ 中断"
		case tk.Finish == "length":
			status = "⚠ 截断"
		case tk.Finish == "stop" || tk.Finish == "":
			status = "✓ 完成"
		default:
			status = "⚠ " + tk.Finish
		}

		// 用户输入
		userText := truncate(tk.Text, 60)
		if userText == "" {
			userText = "(空)"
		}

		// 总结
		summary := truncate(tk.Summary, 80)
		if summary == "" {
			summary = "-"
		}

		sb.WriteString(fmt.Sprintf("| %s | %s | %s | %s |\n",
			formatTime(tk.CreatedAt), userText, summary, status))
	}

	return Result{Title: "历史任务", Output: sb.String()}, nil
}

func (t *HistoryTool) actionDetail(sessionID session.SessionID, tctx Context) (Result, error) {
	detail, err := t.Store.GetConversationDetail(sessionID, 100)
	if err != nil {
		return Result{Title: "对话详情", Output: "查询失败: " + err.Error()}, nil
	}
	if detail == nil {
		return Result{Title: "对话详情", Output: "对话不存在。"}, nil
	}

	if t.IsRunning != nil {
		detail.Running = t.IsRunning(detail.SessionID)
	}

	var sb strings.Builder
	title := detail.Title
	if title == "" {
		title = "(无标题)"
	}
	sb.WriteString(fmt.Sprintf("# 对话: %s\n\n", title))
	sb.WriteString(fmt.Sprintf("ID: `%s`\n\n", detail.SessionID))

	status := "✓ 正常"
	if detail.Running {
		status = "⏳ 执行中"
	} else if detail.Interrupted {
		status = "⚠ 中断"
	}
	sb.WriteString(fmt.Sprintf("状态: %s\n\n", status))

	if detail.CompactionSummary != "" {
		sb.WriteString("## 会话摘要\n\n")
		sb.WriteString(truncate(detail.CompactionSummary, 500))
		sb.WriteString("\n\n")
	}

	if len(detail.Messages) > 0 {
		sb.WriteString("## 对话内容\n\n")
		filtered := filterDetailMessages(detail.Messages)
		for _, msg := range filtered {
			role := "👤 用户"
			if msg.Role == session.RoleAssistant {
				role = "🤖 助手"
			}
			text := truncate(msg.Text, 500)
			sb.WriteString(fmt.Sprintf("**%s** (%s)\n> %s\n\n", role, formatTime(msg.CreatedAt), text))
		}
	}

	// 最终截取最后 5K
	output := sb.String()
	if len(output) > 5120 {
		output = output[len(output)-5120:]
	}

	return Result{Title: "对话详情", Output: output}, nil
}

// filterDetailMessages filters out tool-call-only, ask, and meaningless messages,
// then returns the cleaned list.
func filterDetailMessages(msgs []session.HistoryMessage) []session.HistoryMessage {
	var result []session.HistoryMessage
	for _, msg := range msgs {
		text := strings.TrimSpace(msg.Text)
		if text == "" {
			continue
		}
		// 跳过极短的无意义内容（如单字回复、空白确认）
		if len([]rune(text)) < 4 {
			continue
		}
		// 跳过纯 JSON 工具调用块（通常是工具调用残留）
		if isToolCallJSON(text) {
			continue
		}
		// 跳过 ask_user 工具输出（以 "##" 开头的提问格式 或用户简单的确认）
		if isAskContent(text) {
			continue
		}
		result = append(result, msg)
	}
	return result
}

// isToolCallJSON returns true if the text looks like a raw tool-call JSON blob.
func isToolCallJSON(text string) bool {
	t := strings.TrimSpace(text)
	// 完整 JSON 对象或数组
	if (strings.HasPrefix(t, "{") && strings.HasSuffix(t, "}")) ||
		(strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]")) {
		// 检查是否包含典型的工具调用字段
		if strings.Contains(t, "\"tool\"") || strings.Contains(t, "\"name\"") ||
			strings.Contains(t, "\"input\"") || strings.Contains(t, "\"function\"") {
			return true
		}
	}
	return false
}

// isAskContent returns true if the text appears to be a permission/ask prompt or
// a trivial user confirmation that adds no context.
func isAskContent(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	// 常见的无意义确认回复
	trivial := []string{"y", "yes", "ok", "好", "是", "允许", "同意", "确认", "继续", "proceed", "allow", "approve", "deny", "reject", "once", "always"}
	for _, t := range trivial {
		if lower == t {
			return true
		}
	}
	// 权限请求提示（以 PermissionRequest 或工具名开头的 ask 模式）
	if strings.HasPrefix(lower, "permission request") || strings.HasPrefix(lower, "权限请求") {
		return true
	}
	return false
}

func (t *HistoryTool) actionSearch(directory string, query string, sessionID session.SessionID, limit int, tctx Context) (Result, error) {
	results, err := t.Store.SearchMessagesFullText(directory, query, sessionID, limit)
	if err != nil {
		return Result{Title: "历史搜索", Output: "搜索失败: " + err.Error()}, nil
	}
	if len(results) == 0 {
		return Result{Title: "历史搜索", Output: "未找到匹配的历史记录。"}, nil
	}

	var sb strings.Builder
	scope := "全部对话"
	if sessionID != "" {
		scope = fmt.Sprintf("对话 %s", truncate(string(sessionID), 12))
	}
	sb.WriteString(fmt.Sprintf("# 搜索: %q（%s）\n\n", query, scope))
	sb.WriteString("| # | 对话 | 时间 | 内容 |\n")
	sb.WriteString("|---|------|------|------|\n")
	for i, r := range results {
		title := r.SessionTitle
		if title == "" {
			title = "(无标题)"
		}
		if len(title) > 20 {
			title = title[:20] + "..."
		}
		text := truncate(r.Text, 80)
		sb.WriteString(fmt.Sprintf("| %d | %s | %s | %s |\n",
			i+1, title, formatTime(r.CreatedAt), text))
	}

	return Result{Title: "历史搜索", Output: sb.String()}, nil
}

// --- helpers ---

func formatTime(ts int64) string {
	if ts == 0 {
		return "-"
	}
	t := time.UnixMilli(ts)
	now := time.Now()
	if t.Year() == now.Year() && t.Month() == now.Month() && t.Day() == now.Day() {
		return t.Format("15:04")
	}
	return t.Format("01-02 15:04")
}

func truncate(s string, maxLen int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.TrimSpace(s)
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}
