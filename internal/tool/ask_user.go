package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/askuser"
)

// AskUserTool pauses the agent loop until the user picks one option (or timeout).
type AskUserTool struct {
	Manager *askuser.Manager
}

func NewAskUserTool(m *askuser.Manager) AskUserTool {
	return AskUserTool{Manager: m}
}

func (AskUserTool) ID() string { return "ask_user" }

func (AskUserTool) PermitsParallel() bool { return false }

func (AskUserTool) Description() string {
	return `向用户提出最多 5 个互斥方案并等待单选决策。用户会看到标题列表并点击选择。

调用场景：实现路径有多种合理选择、需要用户拍板时（架构/库/策略/风格等决策）。
禁止场景：不要用来问事实性问题或自己可以查代码/文档确认的问题。

参数说明（严格遵循，否则会调用失败）：
- question（string，必填）：一句话说清楚的决策问题，不能为空
- options（array，必填，2–5 项）：互斥方案列表，每项必须包含：
    · id（string，必填）：简短稳定的英文唯一标识，如 "redis" / "a" / "option_1"；不能为空，不能重复，不能使用保留值 "__custom__"
    · label（string，必填）：用户看到的方案标题，不能为空
    · description（string，可选）：一两句说明利弊
- recommended（string，必填）：必须与某个 option 的 id 完全一致；超时后自动采用此方案
- allow_custom（boolean，可选，默认 true）：是否允许用户输入自定义方案
- timeout_seconds（integer，可选，默认 600）：等待用户选择的超时秒数

常见失败原因：
1. JSON 格式错误（如少了引号、多了逗号）
2. question 为空字符串
3. options 少于 2 项或多于 5 项
4. 某个 option 的 id 或 label 为空
5. 有重复的 option id
6. recommended 不在 options 的 id 列表中

示例调用：
{
  "question": "缓存方案选择",
  "options": [
    {"id": "redis", "label": "Redis", "description": "成熟稳定，需部署服务"},
    {"id": "memcached", "label": "Memcached", "description": "轻量，多线程，功能较少"},
    {"id": "inmemory", "label": "进程内缓存", "description": "零依赖，重启丢失"}
  ],
  "recommended": "redis"
}`
}

func (AskUserTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"question": {
				"type": "string",
				"description": "需要用户决策的问题（必填，不能为空）。一句话说清楚，例如「缓存方案选择」或「数据库用哪种 ORM」"
			},
			"options": {
				"type": "array",
				"description": "2到5个互斥方案（必填）。每项必须有 id（简短英文唯一标识）和 label（中文标题）。id 不能为空、不能重复、不能用保留值 \"__custom__\"",
				"minItems": 2,
				"maxItems": 5,
				"items": {
					"type": "object",
					"properties": {
						"id": { "type": "string", "description": "方案的唯一标识（必填，不能为空，不能重复，不能用 \"__custom__\"）。简短英文，如 a / redis / option_1" },
						"label": { "type": "string", "description": "方案标题，用户看到的文字（必填，不能为空）" },
						"description": { "type": "string", "description": "一两句说明利弊（可选）" }
					},
					"required": ["id", "label"]
				}
			},
			"recommended": {
				"type": "string",
				"description": "推荐方案的 id（必填）。必须与某个 option 的 id 完全一致，超时未选时自动采用此方案"
			},
			"allow_custom": {
				"type": "boolean",
				"description": "是否允许用户在选项之外输入自定义方案（可选，默认 true）"
			},
			"timeout_seconds": {
				"type": "integer",
				"description": "等待用户选择的超时秒数（可选，默认 600）"
			}
		},
		"required": ["question", "options", "recommended"]
	}`)
}

type askUserArgs struct {
	Question       string `json:"question"`
	Options        []askuser.Option `json:"options"`
	Recommended    string `json:"recommended"`
	AllowCustom    *bool  `json:"allow_custom"`
	TimeoutSeconds int    `json:"timeout_seconds"`
}

func (t AskUserTool) Execute(ctx context.Context, args json.RawMessage, tctx Context) (Result, error) {
	if t.Manager == nil {
		return Result{}, fmt.Errorf("ask_user manager not configured")
	}
	var input askUserArgs
	if err := json.Unmarshal(args, &input); err != nil {
		return Result{}, fmt.Errorf("参数解析失败，请检查 JSON 格式: %w", err)
	}
	question := strings.TrimSpace(input.Question)
	if question == "" {
		return Result{}, fmt.Errorf("参数 question 不能为空")
	}
	if len(input.Options) == 0 {
		return Result{}, fmt.Errorf("参数 options 不能为空，至少提供 2 个方案")
	}
	if len(input.Options) > askuser.MaxOptions {
		return Result{}, fmt.Errorf("参数 options 最多 %d 项，当前 %d 项", askuser.MaxOptions, len(input.Options))
	}

	seen := make(map[string]struct{}, len(input.Options))
	opts := make([]askuser.Option, 0, len(input.Options))
	for i, o := range input.Options {
		id := strings.TrimSpace(o.ID)
		label := strings.TrimSpace(o.Label)
		if id == "" {
			return Result{}, fmt.Errorf("options[%d].id 不能为空", i)
		}
		if label == "" {
			return Result{}, fmt.Errorf("options[%d].label 不能为空 (id=%q)", i, id)
		}
		if id == askuser.CustomOptionID {
			return Result{}, fmt.Errorf("option id %q 是保留值，请换一个 id", askuser.CustomOptionID)
		}
		if _, dup := seen[id]; dup {
			return Result{}, fmt.Errorf("options 中有重复的 id %q，请确保每个 id 唯一", id)
		}
		seen[id] = struct{}{}
		opts = append(opts, askuser.Option{
			ID:          id,
			Label:       label,
			Description: strings.TrimSpace(o.Description),
		})
	}
	recommended := strings.TrimSpace(input.Recommended)
	if recommended == "" {
		return Result{}, fmt.Errorf("参数 recommended 不能为空，必须指定一个推荐方案的 id（必须是 options 中某个 id）")
	}
	if _, ok := seen[recommended]; !ok {
		// 帮助 LLM 理解错误：列出实际可用的 id
		ids := make([]string, 0, len(opts))
		for _, o := range opts {
			ids = append(ids, o.ID)
		}
		return Result{}, fmt.Errorf("recommended=%q 不在 options 中，可选值: %s", recommended, strings.Join(ids, ", "))
	}
	allowCustom := true
	if input.AllowCustom != nil {
		allowCustom = *input.AllowCustom
	}
	timeout := askuser.DefaultTimeout
	if input.TimeoutSeconds > 0 {
		timeout = time.Duration(input.TimeoutSeconds) * time.Second
	}

	req := askuser.Request{
		SessionID:   string(tctx.SessionID),
		CallID:      tctx.CallID,
		Question:    question,
		Options:     opts,
		Recommended: recommended,
		AllowCustom: allowCustom,
		Timeout:     timeout,
	}
	pending, err := t.Manager.Begin(req)
	if err != nil {
		return Result{}, err
	}

	deadlineMs := pending.Deadline.UnixMilli()
	meta := map[string]any{
		"ask_user":     true,
		"status":       "waiting",
		"question":     question,
		"options":      opts,
		"recommended":  recommended,
		"allow_custom": allowCustom,
		"deadline":     deadlineMs,
		"timeout_ms":   timeout.Milliseconds(),
		"call_id":      tctx.CallID, // mirrored for UI reply (part.callId can be missing in some streams)
	}
	title := "等待用户选择"
	if tctx.Metadata != nil {
		_ = tctx.Metadata(MetadataUpdate{Title: title, Metadata: meta})
	}

	done := make(chan struct{})
	if tctx.Ctx != nil {
		go func() {
			select {
			case <-tctx.Ctx.Done():
				t.Manager.Cancel(req.SessionID, req.CallID)
			case <-done:
			}
		}()
	}

	var ctxDone <-chan struct{}
	if tctx.Ctx != nil {
		ctxDone = tctx.Ctx.Done()
	} else if ctx != nil {
		ctxDone = ctx.Done()
	}
	reply := t.Manager.Wait(ctxDone, pending)
	close(done)

	if reply.Source == "abort" {
		return Result{
			Title:    "用户决策已取消",
			Metadata: map[string]any{"ask_user": true, "status": "aborted"},
			Output:   "用户取消了决策（会话中止）。请勿继续执行需要该决策的步骤，等待用户新的指示。",
		}, nil
	}

	var chosen askuser.Option
	var out strings.Builder
	switch {
	case reply.OptionID == askuser.CustomOptionID || (reply.CustomText != "" && reply.OptionID == ""):
		custom := strings.TrimSpace(reply.CustomText)
		if custom == "" {
			custom = strings.TrimSpace(reply.OptionID)
		}
		if custom == "" {
			// fall back to recommended
			chosen = optionByID(opts, recommended)
			fmt.Fprintf(&out, "用户自定义内容为空，已回退到推荐方案。\n")
			fmt.Fprintf(&out, "选定方案 ID: %s\n标题: %s\n", chosen.ID, chosen.Label)
			if chosen.Description != "" {
				fmt.Fprintf(&out, "说明: %s\n", chosen.Description)
			}
		} else {
			fmt.Fprintf(&out, "用户选择了自定义方案。\n")
			fmt.Fprintf(&out, "自定义内容: %s\n", custom)
			chosen = askuser.Option{ID: askuser.CustomOptionID, Label: custom}
		}
	default:
		chosen = optionByID(opts, reply.OptionID)
		if chosen.ID == "" {
			chosen = optionByID(opts, recommended)
			fmt.Fprintf(&out, "无效选项，已回退到推荐方案。\n")
		}
		fmt.Fprintf(&out, "选定方案 ID: %s\n标题: %s\n", chosen.ID, chosen.Label)
		if chosen.Description != "" {
			fmt.Fprintf(&out, "说明: %s\n", chosen.Description)
		}
	}
	switch reply.Source {
	case "timeout":
		fmt.Fprintf(&out, "\n（超时 %s 未选择，已自动采用推荐项 %s）\n", timeout, recommended)
	case "user":
		fmt.Fprintf(&out, "\n（用户手动选择）\n")
	}
	fmt.Fprintf(&out, "\n问题: %s\n请按选定方案继续执行。", question)

	resultMeta := map[string]any{
		"ask_user":    true,
		"status":      "answered",
		"source":      reply.Source,
		"option_id":   chosen.ID,
		"option_label": chosen.Label,
	}
	return Result{
		Title:    "用户已选择: " + chosen.Label,
		Metadata: resultMeta,
		Output:   out.String(),
	}, nil
}

func optionByID(opts []askuser.Option, id string) askuser.Option {
	for _, o := range opts {
		if o.ID == id {
			return o
		}
	}
	return askuser.Option{}
}
