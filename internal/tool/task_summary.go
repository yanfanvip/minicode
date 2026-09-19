package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/session"
)

// TaskSummaryTool is a lightweight tool that writes a session's task summary
// into the session table. Agents call it once at the end of a session so that
// future sessions can read the summary as L1 context without an extra LLM call.
type TaskSummaryTool struct {
	SessionStore *session.Store
}

func NewTaskSummaryTool(store *session.Store) TaskSummaryTool {
	return TaskSummaryTool{SessionStore: store}
}

func (TaskSummaryTool) ID() string { return "task_summary" }

func (TaskSummaryTool) Description() string {
	return `会话总结工具：在会话结束前调用，将本次会话的总结写入 session 表。
总结内容会在后续新会话中作为历史任务摘要注入上下文。
- content 必填：≤500 字，提炼本次会话做了什么、改了哪些文件/模块、关键决策、最终结果
- 不复述对话，只提炼关键信息
- 简单闲聊（单条短消息、问候）不需要调用`
}

func (TaskSummaryTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"content": {
				"type": "string",
				"description": "任务总结内容，≤500字"
			}
		},
		"required": ["content"]
	}`)
}

func (t TaskSummaryTool) Execute(ctx context.Context, args json.RawMessage, tctx Context) (Result, error) {
	if t.SessionStore == nil {
		return Result{Title: "会话总结", Output: "session store 不可用。"}, nil
	}

	var params struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return Result{Title: "会话总结", Output: fmt.Sprintf("参数解析失败: %v", err)}, nil
	}

	content := strings.TrimSpace(params.Content)
	if content == "" {
		return Result{Title: "会话总结", Output: "content 不能为空。"}, nil
	}

	if err := t.SessionStore.UpdateTaskSummary(tctx.SessionID, content); err != nil {
		return Result{Title: "会话总结", Output: fmt.Sprintf("写入失败: %v", err)}, nil
	}

	return Result{Title: "会话总结", Output: "✅ 会话总结已保存。"}, nil
}