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
	return `会话总结/进度/遗留事项工具：跟踪任务进度、记录遗留事项并在会话结束时写入最终总结。
action=progress（默认）：更新当前任务进度（topic+content），重复调用覆盖上一次进度；
action=create：写入最终会话总结（仅 content），会话结束前必须调用；
action=record：记录一条遗留事项（kind=issue|todo|info，content 自包含），返回 id；
action=done：把遗留事项标记完成（id=record 返回的 id）；
action=list：查询本会话遗留事项（可选 kind/status 过滤，默认只列 open）。
总结内容会在后续新会话中作为历史任务摘要注入上下文；open 的遗留事项会自动注入为「遗留事项（未完成）」清单（跨会话、跨轮），供后续会话续做或由 action=done 勾销。
参数: action(progress|create|record|done|list), topic(progress时标题), content(进度/总结/事项内容), kind(record时 issue|todo|info，默认 todo；list时可选过滤), id(done时事项id), status(list时可选过滤 open|done)`
}

func (TaskSummaryTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"action": {
				"type": "string",
				"enum": ["progress", "create", "record", "done", "list"],
				"description": "progress=更新当前任务进度(默认), create=写入最终会话总结, record=记录遗留事项, done=标记事项完成, list=查询遗留事项"
			},
			"topic": {
				"type": "string",
				"description": "进度标题，如「实现 todolist 功能」(progress时建议填写)"
			},
			"content": {
				"type": "string",
				"description": "进度内容(progress)、总结内容(create)或事项内容(record，需自包含)，≤500字"
			},
			"kind": {
				"type": "string",
				"enum": ["issue", "todo", "info"],
				"description": "事项类型：issue=发现的问题, todo=未完成任务(默认), info=关键信息；list 时可选过滤"
			},
			"id": {
				"type": "string",
				"description": "事项 id（record 返回；done 时必填）"
			},
			"status": {
				"type": "string",
				"enum": ["open", "done"],
				"description": "list 时可选的状态过滤，默认 open"
			}
		},
		"required": ["action"]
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
		Kind    string `json:"kind"`
		ID      string `json:"id"`
		Status  string `json:"status"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return Result{Title: "会话总结", Output: fmt.Sprintf("参数解析失败: %v", err)}, nil
	}

	action := strings.TrimSpace(strings.ToLower(params.Action))
	if action == "" {
		action = "progress"
	}

	content := strings.TrimSpace(params.Content)

	switch action {
	case "progress", "create", "record":
		if content == "" {
			return Result{Title: "会话总结", Output: "content 不能为空。"}, nil
		}
	}

	switch action {
	case "progress":
		return t.executeProgress(params.Topic, content, tctx)
	case "create":
		return t.executeCreate(content, tctx)
	case "record":
		return t.executeRecord(params.Kind, content, tctx)
	case "done":
		return t.executeDone(params.ID)
	case "list":
		return t.executeList(params.Kind, params.Status, tctx)
	default:
		return Result{Title: "会话总结", Output: "action 须为 progress/create/record/done/list。"}, nil
	}
}

func (t TaskSummaryTool) executeRecord(kind, content string, tctx Context) (Result, error) {
	kind = strings.TrimSpace(strings.ToLower(kind))
	if kind == "" {
		kind = session.ItemKindTodo
	}
	if !session.ValidItemKind(kind) {
		return Result{Title: "遗留事项", Output: "kind 须为 issue、todo 或 info。"}, nil
	}

	item, err := t.SessionStore.AddSessionItem(tctx.SessionID, kind, content)
	if err != nil {
		return Result{Title: "遗留事项", Output: fmt.Sprintf("写入失败: %v", err)}, nil
	}
	return Result{Title: "遗留事项", Output: fmt.Sprintf("✅ 已记录 [%s] %s（后续会自动注入未完成清单，完成后用 action=done、id=%s 勾销）", item.Kind, item.ID, item.ID)}, nil
}

func (t TaskSummaryTool) executeDone(itemID string) (Result, error) {
	itemID = strings.TrimSpace(itemID)
	if itemID == "" {
		return Result{Title: "遗留事项", Output: "id 不能为空（record 返回的事项 id）。"}, nil
	}
	if err := t.SessionStore.SetSessionItemStatus(itemID, session.ItemStatusDone); err != nil {
		return Result{Title: "遗留事项", Output: fmt.Sprintf("标记失败: %v", err)}, nil
	}
	return Result{Title: "遗留事项", Output: fmt.Sprintf("✅ 已标记完成：%s", itemID)}, nil
}

func (t TaskSummaryTool) executeList(kind, status string, tctx Context) (Result, error) {
	kind = strings.TrimSpace(strings.ToLower(kind))
	status = strings.TrimSpace(strings.ToLower(status))
	if status == "" {
		status = session.ItemStatusOpen
	}
	if kind != "" && !session.ValidItemKind(kind) {
		return Result{Title: "遗留事项", Output: "kind 须为 issue、todo 或 info。"}, nil
	}
	if !session.ValidItemStatus(status) {
		return Result{Title: "遗留事项", Output: "status 须为 open 或 done。"}, nil
	}

	items, err := t.SessionStore.ListSessionItems(tctx.SessionID, kind, status)
	if err != nil {
		return Result{Title: "遗留事项", Output: fmt.Sprintf("查询失败: %v", err)}, nil
	}
	if len(items) == 0 {
		return Result{Title: "遗留事项", Output: fmt.Sprintf("（本会话没有 %s 状态的遗留事项）", status)}, nil
	}
	var sb strings.Builder
	for _, it := range items {
		sb.WriteString(fmt.Sprintf("- [%s] %s %s\n", it.Kind, it.ID, it.Content))
	}
	return Result{Title: "遗留事项", Output: strings.TrimSpace(sb.String())}, nil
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
