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
	return `会话进度/总结/遗留事项工具。action=progress 更新任务进度（topic+content，覆盖上一次）；
create 写最终总结（会话结束且有可复用结果时）；record 记遗留事项（kind=issue|todo|info，content 自包含，返回 id）；
done 勾销事项（id）；list 查询事项（可选 kind/status 过滤，默认 open）；
finish 写任务结束标记（任务真正完成时必须调用一次，用于判定任务是否中途中断）。
调用时机与示例见「任务进度与会话总结」章节；open 事项会自动注入后续轮次/新会话。
参数: action(progress|create|record|done|list|finish), topic, content, kind, id(done), status(list)`
}

func (TaskSummaryTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"action": {
				"type": "string",
				"enum": ["progress", "create", "record", "done", "list", "finish"],
				"description": "progress=更新当前任务进度(默认), create=写入最终会话总结, record=记录遗留事项, done=标记事项完成, list=查询遗留事项, finish=写任务结束标记(任务完成时必须调用)"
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
		ID      flexString `json:"id"`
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
		return t.executeDone(string(params.ID))
	case "list":
		return t.executeList(params.Kind, params.Status, tctx)
	case "finish":
		return t.executeFinish(tctx)
	default:
		return Result{Title: "会话总结", Output: "action 须为 progress/create/record/done/list/finish。"}, nil
	}
}

// executeFinish writes the task end marker: the run currently in flight for
// this session is marked done. The agent must call this once when the task is
// actually finished — a run that ends without it is treated as interrupted and
// its context is summarized into the next run to continue the work.
func (t TaskSummaryTool) executeFinish(tctx Context) (Result, error) {
	if t.SessionStore == nil {
		return Result{Title: "任务结束标记", Output: "session store 不可用。"}, nil
	}
	ok, err := t.SessionStore.FinishLatestTaskRun(tctx.SessionID, string(tctx.MessageID))
	if err != nil {
		return Result{Title: "任务结束标记", Output: fmt.Sprintf("写入失败: %v", err)}, nil
	}
	if !ok {
		return Result{Title: "任务结束标记", Output: "⚠️ 没有进行中的任务运行记录可标记（可能已结束）。"}, nil
	}
	return Result{Title: "任务结束标记", Output: "✅ 任务结束标记已写入。"}, nil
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
