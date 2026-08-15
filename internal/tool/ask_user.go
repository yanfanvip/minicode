package tool

import (
	"bytes"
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

参数说明：
- question（string，必填）：一句话说清楚的决策问题
- options（array，必填，2–5 项）：互斥方案列表。支持两种格式：
    · 字符串数组（推荐）：每项格式 "id: 标题" 或 "id: 标题 - 说明"
    · 对象数组：每项 {id, label, description?}
    id 为简短英文标识（如 "redis" / "a"），不能重复，不能用 "__custom__"
- recommended（string，必填）：某个 option 的 id，超时后自动采用
- allow_custom（boolean，可选，默认 true）
- timeout_seconds（integer，可选，默认 600）

示例（字符串数组格式）：
{"question": "缓存方案选择", "options": ["redis: Redis - 成熟稳定", "memcached: Memcached - 轻量", "inmemory: 进程内缓存 - 零依赖"], "recommended": "redis"}

示例（对象数组格式）：
{"question": "缓存方案选择", "options": [{"id": "redis", "label": "Redis"}, {"id": "memcached", "label": "Memcached"}], "recommended": "redis"}`
}

func (AskUserTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"question": {
				"type": "string",
				"description": "需要用户决策的问题（必填）。一句话说清楚"
			},
			"options": {
				"description": "2到5个互斥方案（必填）。推荐用字符串数组，每项 'id: 标题 - 说明'；也可用对象数组 [{id,label,description?}]",
				"oneOf": [
					{
						"type": "array",
						"items": { "type": "string" },
						"minItems": 2,
						"maxItems": 5
					},
					{
						"type": "array",
						"items": {
							"type": "object",
							"properties": {
								"id": { "type": "string" },
								"label": { "type": "string" },
								"description": { "type": "string" }
							},
							"required": ["id", "label"]
						},
						"minItems": 2,
						"maxItems": 5
					}
				]
			},
			"recommended": {
				"type": "string",
				"description": "推荐方案的 id（必填），必须是 options 中某个 id"
			},
			"allow_custom": {
				"type": "boolean",
				"description": "是否允许用户自定义方案（可选，默认 true）"
			},
			"timeout_seconds": {
				"type": "integer",
				"description": "等待超时秒数（可选，默认 600）"
			}
		},
		"required": ["question", "options", "recommended"]
	}`)
}

// askUserArgs uses json.RawMessage for Options to support both
// string array ("id: label - desc") and object array ({id, label, desc}) formats.
type askUserArgs struct {
	Question       string          `json:"question"`
	Options        json.RawMessage `json:"options"`
	Recommended    string          `json:"recommended"`
	AllowCustom    *bool           `json:"allow_custom"`
	TimeoutSeconds int             `json:"timeout_seconds"`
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

	opts, err := parseOptions(input.Options)
	if err != nil {
		return Result{}, err
	}

	recommended := strings.TrimSpace(input.Recommended)
	if recommended == "" {
		return Result{}, fmt.Errorf("参数 recommended 不能为空，必须指定一个推荐方案的 id")
	}
	// Auto-adjust recommended if it was affected by dedup suffix
	optsByID := make(map[string]struct{}, len(opts))
	for _, o := range opts {
		optsByID[o.ID] = struct{}{}
	}
	if _, ok := optsByID[recommended]; !ok {
		// If original recommended is a prefix of a deduped ID, use that
		found := false
		for id := range optsByID {
			if strings.HasPrefix(id, recommended+"_") {
				recommended = id
				found = true
				break
			}
		}
		if !found {
			ids := make([]string, 0, len(opts))
			for _, o := range opts {
				ids = append(ids, o.ID)
			}
			return Result{}, fmt.Errorf("recommended=%q 不在 options 中，可选值: %s", recommended, strings.Join(ids, ", "))
		}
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

// ---------------------------------------------------------------------------
// Flexible options parsing (string[] or object[] with auto-dedup/trim)
// ---------------------------------------------------------------------------

// parseOptions decodes options from either string[] or object[] format,
// applying automatic trim and deduplication for robustness.
func parseOptions(raw json.RawMessage) ([]askuser.Option, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil, fmt.Errorf("options 不能为空")
	}
	if string(raw) == "null" {
		return nil, fmt.Errorf("options 不能为 null")
	}

	// Try as raw array, then peek element type.
	var probe []json.RawMessage
	if err := json.Unmarshal(raw, &probe); err != nil {
		// Some LLMs serialize the array as a JSON string (double-serialized).
		// e.g. options: "[\"a: Alpha\", \"b: Beta\"]" instead of options: ["a: Alpha", "b: Beta"]
		// Try decoding the raw as a string first, then re-parse as array.
		var s string
		if sErr := json.Unmarshal(raw, &s); sErr == nil {
			if sErr2 := json.Unmarshal([]byte(s), &probe); sErr2 == nil && len(probe) > 0 {
				goto parsed
			}
		}
		return nil, fmt.Errorf("options 必须是数组: %w", err)
	}
parsed:
	if len(probe) == 0 {
		return nil, fmt.Errorf("options 不能为空，至少提供 2 个方案")
	}

	// Peek first element to decide format
	first := bytes.TrimSpace(probe[0])
	if len(first) > 0 && first[0] == '{' {
		return parseObjectOptions(probe)
	}
	return parseStringOptions(probe)
}

// parseObjectOptions parses []json.RawMessage where each element is an object with id/label/description.
func parseObjectOptions(raws []json.RawMessage) ([]askuser.Option, error) {
	var opts []askuser.Option
	for i, raw := range raws {
		var o struct {
			ID          string `json:"id"`
			Label       string `json:"label"`
			Description string `json:"description"`
		}
		if err := json.Unmarshal(raw, &o); err != nil {
			return nil, fmt.Errorf("options[%d] 解析失败: %w", i, err)
		}
		opts = append(opts, askuser.Option{
			ID:          strings.TrimSpace(o.ID),
			Label:       strings.TrimSpace(o.Label),
			Description: strings.TrimSpace(o.Description),
		})
	}
	return dedupOptions(opts)
}

// parseStringOptions parses []json.RawMessage where each element is a JSON string.
func parseStringOptions(raws []json.RawMessage) ([]askuser.Option, error) {
	strs := make([]string, 0, len(raws))
	for i, raw := range raws {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, fmt.Errorf("options[%d] 不是有效字符串: %w", i, err)
		}
		strs = append(strs, s)
	}
	return parseStringValues(strs)
}

// parseStringValues parses option strings in "id: label" or "id: label - description" format.
func parseStringValues(strs []string) ([]askuser.Option, error) {
	var opts []askuser.Option
	for i, s := range strs {
		s = strings.TrimSpace(s)
		if s == "" {
			continue // skip empty entries
		}

		id, label, desc := parseOptionString(s)
		if id == "" || label == "" {
			return nil, fmt.Errorf("options[%d] %q 格式不正确，应为 'id: 标题' 或 'id: 标题 - 说明'", i, s)
		}
		opts = append(opts, askuser.Option{
			ID:          id,
			Label:       label,
			Description: desc,
		})
	}
	return dedupOptions(opts)
}

// parseOptionString parses "id: label" or "id: label - description" into (id, label, desc).
func parseOptionString(s string) (id, label, desc string) {
	// Split on first ":"
	colonIdx := strings.Index(s, ":")
	if colonIdx < 0 {
		return "", s, "" // no colon: treat whole string as label, id will be empty → error
	}
	id = strings.TrimSpace(s[:colonIdx])
	rest := strings.TrimSpace(s[colonIdx+1:])
	if rest == "" {
		return id, id, "" // label defaults to id
	}

	// Split on first " - " (with spaces) for description
	dashIdx := strings.Index(rest, " - ")
	if dashIdx >= 0 {
		label = strings.TrimSpace(rest[:dashIdx])
		desc = strings.TrimSpace(rest[dashIdx+3:])
	} else {
		label = rest
	}
	return id, label, desc
}

// dedupOptions validates and deduplicates options. Auto-fixes duplicate IDs by appending suffix,
// auto-fixes empty labels by using ID, and skips reserved IDs.
func dedupOptions(opts []askuser.Option) ([]askuser.Option, error) {
	if len(opts) == 0 {
		return nil, fmt.Errorf("options 不能为空，至少提供 2 个方案")
	}
	if len(opts) > askuser.MaxOptions {
		return nil, fmt.Errorf("options 最多 %d 项，当前 %d 项", askuser.MaxOptions, len(opts))
	}

	seen := make(map[string]int, len(opts)) // id → count
	var result []askuser.Option
	for _, o := range opts {
		id := strings.TrimSpace(o.ID)
		label := strings.TrimSpace(o.Label)
		if id == "" {
			return nil, fmt.Errorf("option id 不能为空（label=%q）", label)
		}
		if label == "" {
			label = id // auto-fix: use id as label
		}
		if id == askuser.CustomOptionID {
			return nil, fmt.Errorf("option id %q 是保留值，请换一个 id", askuser.CustomOptionID)
		}

		// Auto-dedup: append suffix for duplicate IDs instead of failing
		if count, dup := seen[id]; dup {
			id = fmt.Sprintf("%s_%d", id, count+1)
		}
		seen[id]++

		result = append(result, askuser.Option{
			ID:          id,
			Label:       label,
			Description: strings.TrimSpace(o.Description),
		})
	}
	return result, nil
}
