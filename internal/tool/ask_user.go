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
	return `向用户提出最多 5 个互斥方案并等待单选决策。

在实现路径有多种合理选择、需要用户拍板时调用（架构/库/策略等）。
提供清晰 question、2–5 个 options（id+label+可选 description），并指定 recommended（超时 10 分钟后自动采用）。
allow_custom=true 时用户可在末尾自定义方案。

不要用此工具询问事实性或可自行查代码的问题。`
}

func (AskUserTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"question": {
				"type": "string",
				"description": "需要用户决策的问题（简洁明确）"
			},
			"options": {
				"type": "array",
				"description": "可选方案，2–5 项",
				"minItems": 2,
				"maxItems": 5,
				"items": {
					"type": "object",
					"properties": {
						"id": { "type": "string", "description": "稳定短 id，如 a / redis / option_1" },
						"label": { "type": "string", "description": "方案标题" },
						"description": { "type": "string", "description": "一两句说明利弊" }
					},
					"required": ["id", "label"]
				}
			},
			"recommended": {
				"type": "string",
				"description": "推荐选项的 id；超时未选时自动采用"
			},
			"allow_custom": {
				"type": "boolean",
				"description": "是否允许用户自定义方案（作为最后一项）",
				"default": true
			},
			"timeout_seconds": {
				"type": "integer",
				"description": "等待秒数，默认 600（10 分钟）"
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
		return Result{}, fmt.Errorf("invalid ask_user args: %w", err)
	}
	question := strings.TrimSpace(input.Question)
	if question == "" {
		return Result{}, fmt.Errorf("question is required")
	}
	if len(input.Options) < 2 || len(input.Options) > askuser.MaxOptions {
		return Result{}, fmt.Errorf("options must have 2–%d items", askuser.MaxOptions)
	}

	seen := make(map[string]struct{}, len(input.Options))
	opts := make([]askuser.Option, 0, len(input.Options))
	for i, o := range input.Options {
		id := strings.TrimSpace(o.ID)
		label := strings.TrimSpace(o.Label)
		if id == "" || label == "" {
			return Result{}, fmt.Errorf("options[%d] needs id and label", i)
		}
		if id == askuser.CustomOptionID {
			return Result{}, fmt.Errorf("option id %q is reserved", askuser.CustomOptionID)
		}
		if _, dup := seen[id]; dup {
			return Result{}, fmt.Errorf("duplicate option id %q", id)
		}
		seen[id] = struct{}{}
		opts = append(opts, askuser.Option{
			ID:          id,
			Label:       label,
			Description: strings.TrimSpace(o.Description),
		})
	}
	recommended := strings.TrimSpace(input.Recommended)
	if _, ok := seen[recommended]; !ok {
		return Result{}, fmt.Errorf("recommended %q is not in options", recommended)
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
