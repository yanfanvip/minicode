package tool

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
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
	return `向用户提出 2–5 个互斥方案并等待单选决策。用户会看到标题列表并点击选择。

何时用：实现路径/设计有多种合理选择、需要用户拍板（架构/依赖/策略/风格）。
何时不用：事实性问题，或自己读代码/查文档就能确认的问题。

参数（每一条不满足都会直接调用失败）：
- question（string，必填）：一句话说清楚的决策问题，不能为空
- options（string 数组，必填，2–5 项）：每项严格为 "id: 标题" 或 "id: 标题 - 说明"
    id 为短英文小写标识（如 a、redis）：非空、不重复、不得用 "__custom__"
    ⚠️ 每项必须以 "id: "（英文冒号+空格）开头；中文或缺前缀的项无法生成 id，必然报错
    也兼容对象格式 {"id": "...", "title": "...", "description": "..."}，但仍优先用字符串格式
- recommended（integer，必填）：推荐项下标，从 0 开始，必须 < options 数量（2 项只能填 0/1）
- allow_custom / timeout_seconds：可选，默认 true / 600

简短示例：
{"question": "用哪种缓存方案？", "options": ["redis: Redis - 成熟稳定", "memc: Memcached - 轻量零依赖"], "recommended": 0}

常见失败（避免）：
❌ 缺 id 前缀：["Redis - 成熟稳定", "Memcached - 轻量"] → 应为 ["redis: Redis - 成熟稳定", ...]
❌ recommended 越界：2 个选项却填 2（有效范围 0–1）
❌ 上一次调用未回复就再发一次 → 报 "already pending"，同问题不要重复调用
❌ question 为空、JSON 格式错误、选项少于 2 或多于 5 个`
}

func (AskUserTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"question": {
				"type": "string",
				"description": "需要用户决策的问题（必填，非空）。一句话说清楚"
			},
			"options": {
				"type": "array",
				"items": { "type": "string" },
				"minItems": 2,
				"maxItems": 5,
				"description": "2到5个互斥方案（必填）。每项必须为 'id: 标题 - 说明' 或 'id: 标题' 格式，id 为简短英文标识。禁止不带 id: 前缀的格式。也兼容对象 {\"id\":..., \"title\":..., \"description\":...}"
			},
			"recommended": {
				"type": "integer",
				"description": "推荐方案的数组下标（必填，从 0 开始且必须小于 options 数量），超时后自动采用"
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

// askUserArgs receives options as a plain string array in the format "id: Label - Desc".
// Options is tolerant: models frequently emit object entries ({"id":...,"title":...})
// despite the schema asking for strings; optionStrings normalizes both shapes.
type askUserArgs struct {
	Question       string        `json:"question"`
	Options        optionStrings `json:"options"`
	Recommended    flexInt       `json:"recommended"`
	AllowCustom    *flexBool     `json:"allow_custom"`
	TimeoutSeconds flexInt       `json:"timeout_seconds"`
}

// optionStrings unmarshals the "options" field from either a string array
// ("id: label - desc") or an object array ({"id":..., "title":..., "description":...}),
// including mixed arrays. Object entries are normalized to the canonical string
// form so the downstream parseStringValues pipeline keeps working unchanged.
// A whole-array JSON string ("[\"选1\",\"选2\"]") is unwrapped one level: some
// models encode the entire options list as a single string.
type optionStrings []string

func (o *optionStrings) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return fmt.Errorf("options 应为数组: %w", err)
		}
		trimmed = bytes.TrimSpace([]byte(s))
		// The inner array may itself have been cut off mid-stream when the
		// outer repair closed the wrapping string first.
		if fixed, ok := repairTruncatedJSON(trimmed); ok {
			trimmed = fixed
		}
	}
	var items []json.RawMessage
	if err := json.Unmarshal(trimmed, &items); err != nil {
		return fmt.Errorf("options 应为数组: %w", err)
	}
	out, err := flattenOptionItems(nil, items)
	if err != nil {
		return err
	}
	*o = pairBareIDTitle(out)
	return nil
}

// flattenOptionItems recursively flattens option entries. Nested arrays are
// tolerated: models sometimes wrap the whole option list (or each id/title
// pair) in an extra array layer; "["-prefixed elements are expanded recursively.
func flattenOptionItems(dst []string, items []json.RawMessage) ([]string, error) {
	for _, item := range items {
		trimmed := bytes.TrimSpace(item)
		if len(trimmed) == 0 {
			continue
		}
		switch trimmed[0] {
		case '"':
			var s string
			if err := json.Unmarshal(trimmed, &s); err != nil {
				return nil, err
			}
			dst = append(dst, s)
		case '{':
			var obj map[string]json.RawMessage
			if err := json.Unmarshal(trimmed, &obj); err != nil {
				return nil, fmt.Errorf("options 元素不是合法对象: %w", err)
			}
			s, err := normalizeOptionObject(obj)
			if err != nil {
				return nil, err
			}
			dst = append(dst, s)
		case '[':
			var inner []json.RawMessage
			if err := json.Unmarshal(trimmed, &inner); err != nil {
				return nil, fmt.Errorf("options 元素不是合法数组: %w", err)
			}
			var err error
			dst, err = flattenOptionItems(dst, inner)
			if err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("options 元素必须是字符串、对象或数组，收到: %s。正确格式如 \"id: 标题 - 说明\" 或 {\"id\":\"...\",\"title\":\"...\"}", string(trimmed))
		}
	}
	return dst, nil
}

// bareIDRe matches a short ASCII identifier usable as an option id.
var bareIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

// looksCanonicalOption reports whether s is already in "id: label" form
// (half-width colon preceded by a short ASCII identifier).
func looksCanonicalOption(s string) bool {
	colon := strings.Index(s, ":")
	if colon <= 0 {
		return false
	}
	return bareIDRe.MatchString(strings.TrimSpace(s[:colon]))
}

// pairBareIDTitle repairs the malformed shape where models split each option
// into alternating bare id/title strings, e.g. ["a_only", "仅 A：...", "ab", ...].
// Pairing only kicks in when the whole list is bare entries, even-indexed ones
// are all short ASCII identifiers and odd-indexed ones are all non-identifiers;
// otherwise the list is returned unchanged (no false merging of plain word
// labels like ["Python", "Go", "Rust", "Java"]).
func pairBareIDTitle(strs []string) []string {
	if len(strs) < 2 || len(strs)%2 != 0 {
		return strs
	}
	for i, s := range strs {
		s = strings.TrimSpace(s)
		if s == "" || looksCanonicalOption(s) {
			return strs
		}
		isID := bareIDRe.MatchString(s)
		if i%2 == 0 && !isID {
			return strs
		}
		if i%2 == 1 && isID {
			return strs
		}
	}
	out := make([]string, 0, len(strs)/2)
	for i := 0; i < len(strs); i += 2 {
		out = append(out, strings.TrimSpace(strs[i])+": "+strings.TrimSpace(strs[i+1]))
	}
	return out
}

// normalizeOptionObject flattens {"id","title","description"}-style entries into
// the canonical "id: label - desc" string. Recognized keys: id/key → id,
// title/label/name → label, description/desc/detail/details → description.
func normalizeOptionObject(obj map[string]json.RawMessage) (string, error) {
	get := func(keys ...string) string {
		for _, k := range keys {
			if raw, ok := obj[k]; ok {
				var s string
				if json.Unmarshal(raw, &s) == nil {
					return strings.TrimSpace(s)
				}
			}
		}
		return ""
	}
	id := get("id", "key")
	label := get("title", "label", "name")
	desc := get("description", "desc", "detail", "details")
	if label == "" {
		// Allow {"id": "..."} alone: label defaults to id downstream.
		label = id
	}
	if label == "" {
		return "", fmt.Errorf("options 对象元素缺少 id/title 字段: %v", obj)
	}
	if id == "" {
		// No id: derive one now so the "id: " prefix is always present —
		// a bare label containing ':' would otherwise be misparsed as id.
		id = autoIDFromLabel(label)
	}
	s := id + ": " + label
	if desc != "" {
		s += " - " + desc
	}
	return s, nil
}

// decodeAskUserArgs parses tool arguments, tolerating streams that were cut off
// mid-payload (the stream layer marks calls ready even when the provider closed
// early): truncated JSON gets its unclosed string/brackets repaired and retried
// before giving up.
func decodeAskUserArgs(args json.RawMessage) (askUserArgs, error) {
	var input askUserArgs
	err := json.Unmarshal(args, &input)
	if err == nil {
		return input, nil
	}
	if fixed, ok := repairTruncatedJSON(args); ok {
		var retried askUserArgs
		if err2 := json.Unmarshal(fixed, &retried); err2 == nil {
			return retried, nil
		}
	}
	return askUserArgs{}, fmt.Errorf("参数解析失败，请检查 JSON 格式: %w", err)
}

// repairTruncatedJSON closes an unclosed trailing string and/or open brackets
// so a payload cut off mid-stream can still be decoded. Returns false when the
// input is malformed in ways simple bracket-closing cannot fix (e.g. mismatched
// closers) — the caller then reports the original error.
func repairTruncatedJSON(in []byte) ([]byte, bool) {
	var stack []byte
	inString := false
	esc := false
	for _, b := range in {
		if inString {
			switch {
			case esc:
				esc = false
			case b == '\\':
				esc = true
			case b == '"':
				inString = false
			}
			continue
		}
		switch b {
		case '"':
			inString = true
		case '{':
			stack = append(stack, '}')
		case '[':
			stack = append(stack, ']')
		case '}', ']':
			if len(stack) == 0 || stack[len(stack)-1] != b {
				return nil, false
			}
			stack = stack[:len(stack)-1]
		}
	}
	if len(stack) == 0 && !inString {
		return nil, false // nothing to repair
	}
	fixed := make([]byte, 0, len(in)+len(stack)+1)
	fixed = append(fixed, in...)
	if inString {
		fixed = append(fixed, '"')
	}
	for i := len(stack) - 1; i >= 0; i-- {
		fixed = append(fixed, stack[i])
	}
	return fixed, true
}

func (t AskUserTool) Execute(ctx context.Context, args json.RawMessage, tctx Context) (Result, error) {
	if t.Manager == nil {
		return Result{}, fmt.Errorf("ask_user manager not configured")
	}
	input, err := decodeAskUserArgs(args)
	if err != nil {
		return Result{}, err
	}
	question := strings.TrimSpace(input.Question)
	if question == "" {
		return Result{}, fmt.Errorf("参数 question 不能为空")
	}

	opts, err := parseStringValues(input.Options)
	if err != nil {
		return Result{}, err
	}

	// Convert recommended index to id
	if input.Recommended < 0 || int(input.Recommended) >= len(opts) {
		ids := make([]string, 0, len(opts))
		for i, o := range opts {
			ids = append(ids, fmt.Sprintf("%d:%s", i, o.ID))
		}
		return Result{}, fmt.Errorf("recommended=%d 超出范围（0–%d），可选: %s", input.Recommended, len(opts)-1, strings.Join(ids, ", "))
	}
	recommended := opts[input.Recommended].ID
	allowCustom := true
	if input.AllowCustom != nil {
		allowCustom = bool(*input.AllowCustom)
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
		"ask_user":     true,
		"status":       "answered",
		"source":       reply.Source,
		"option_id":    chosen.ID,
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
// Options parsing (string array with auto-dedup/trim)
// ---------------------------------------------------------------------------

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
// parseOptionString parses "id: label" or "id: label - description" into (id, label, desc).
// If no colon is found, the entire string is treated as label and an auto-generated id is returned.
func parseOptionString(s string) (id, label, desc string) {
	// Split on first ":"
	colonIdx := strings.Index(s, ":")
	if colonIdx < 0 {
		// No colon: auto-generate id from label to avoid breaking the flow.
		// The Description prompt warns against this, but we handle it gracefully.
		label = s
		id = autoIDFromLabel(s)
		return id, label, ""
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

// autoIDFromLabel generates a short id from a label by taking the first word,
// lowercasing it, and stripping non-alphanumeric characters.
// autoIDFromLabel generates a short id from a label by taking the first word,
// lowercasing it, and stripping non-alphanumeric characters.
func autoIDFromLabel(label string) string {
	label = strings.TrimSpace(label)
	if label == "" {
		return ""
	}
	// Take first word or first 12 chars, whichever is shorter
	maxEnd := len(label)
	if maxEnd > 12 {
		maxEnd = 12
	}
	end := strings.IndexAny(label, " \t—–-,")
	if end < 0 || end > maxEnd {
		end = maxEnd
	}
	id := strings.ToLower(label[:end])
	// Strip non-alphanumeric
	var b strings.Builder
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
} // dedupOptions validates and deduplicates options. Auto-fixes duplicate IDs by appending suffix,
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

		// Auto-dedup: append suffix for duplicate IDs instead of failing.
		// Re-check each candidate against `seen` (not just the original id)
		// so a renamed id (e.g. "a_2") can't collide with a later *literal*
		// option id that happens to equal it — that previously produced two
		// options sharing the same final ID, silently.
		base := id
		for attempt := 1; seen[id] > 0; attempt++ {
			id = fmt.Sprintf("%s_%d", base, attempt+1)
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
