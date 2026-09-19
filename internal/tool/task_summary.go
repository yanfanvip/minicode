package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/session"
)

// TaskSummaryTool is a lightweight tool that writes session progress or a final
// summary into the session table. Agents call action=progress during the session
// to track task progress (overwrites previous progress), and action=create at
// the end to write the final summary. Future sessions read the summary as L1
// context without an extra LLM call.
type TaskSummaryTool struct {
	SessionStore *session.Store
}

func NewTaskSummaryTool(store *session.Store) TaskSummaryTool {
	return TaskSummaryTool{SessionStore: store}
}

func (TaskSummaryTool) ID() string { return "task_summary" }

func (TaskSummaryTool) Description() string {
	return `会话总结/进度工具：跟踪任务进度并在会话结束时写入最终总结。
action=progress（默认）：更新当前任务进度（topic+content），重复调用覆盖上一次进度；
action=create：写入最终会话总结（仅 content），会话结束前必须调用。
总结内容会在后续新会话中作为历史任务摘要注入上下文。
参数: action(progress|create), topic(progress时标题), content(进度内容或总结内容)`
}

func (TaskSummaryTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"action": {
				"type": "string",
				"enum": ["progress", "create"],
				"description": "progress=更新当前任务进度(默认), create=写入最终会话总结"
			},
			"topic": {
				"type": "string",
				"description": "进度标题，如「实现 todolist 功能」(progress时建议填写)"
			},
			"content": {
				"type": "string",
				"description": "进度内容(progress)或总结内容(create)，≤500字"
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
		Action  string `json:"action"`
		Topic   string `json:"topic"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return Result{Title: "会话总结", Output: fmt.Sprintf("参数解析失败: %v", err)}, nil
	}

	action := strings.TrimSpace(strings.ToLower(params.Action))
	if action == "" {
		action = "progress"
	}

	content := strings.TrimSpace(params.Content)
	if content == "" {
		return Result{Title: "会话总结", Output: "content 不能为空。"}, nil
	}

	switch action {
	case "progress":
		return t.executeProgress(params.Topic, content, tctx)
	case "create":
		return t.executeCreate(content, tctx)
	default:
		return Result{Title: "会话总结", Output: "action 须为 progress 或 create。"}, nil
	}
}

func (t TaskSummaryTool) executeProgress(topic, content string, tctx Context) (Result, error) {
	topic = strings.TrimSpace(topic)
	var text string
	if topic != "" {
		text = fmt.Sprintf("[%s] %s", topic, content)
	} else {
		text = content
	}

	if err := t.SessionStore.UpdateTaskSummary(tctx.SessionID, text); err != nil {
		return Result{Title: "任务进度", Output: fmt.Sprintf("写入失败: %v", err)}, nil
	}

	display := topic
	if display == "" {
		display = content
		if len(display) > 40 {
			display = display[:40] + "…"
		}
	}
	return Result{Title: "任务进度", Output: fmt.Sprintf("✅ 进度已更新：%s", display)}, nil
}

func (t TaskSummaryTool) executeCreate(content string, tctx Context) (Result, error) {
	if err := t.SessionStore.UpdateTaskSummary(tctx.SessionID, content); err != nil {
		return Result{Title: "会话总结", Output: fmt.Sprintf("写入失败: %v", err)}, nil
	}
	return Result{Title: "会话总结", Output: "✅ 会话总结已保存。"}, nil
}
