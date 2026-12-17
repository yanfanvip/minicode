package agent

import (
	"encoding/json"

	"github.com/prasenjeet-symon/minicode/internal/provider"
)

// 「同一 turn 内图片只发一次」：LLM API 无状态，同一 turn 的每个 step 都会把
// 当前 turn 的全部历史重发一遍，图片首当其冲（每个 step 都按视觉 token 计费）。
// 图片一旦在某个 step 真实发送给模型，后续 step 就降级为文字描述/占位——
// 图片内容对模型而言已进入上下文（同 turn 内是同一段对话），无需重复附原始图。
//
// 追踪器按 turn 存活（loop.go RunLoop 内的局部变量）：跨 turn 由
// dropStaleImages（imageProtectRecentUserTurns=1）负责降级，两者叠加后任何
// 图片在整个会话里最多真实发送一次。

const imageOmitLabelStale = "历史图片已省略"

// imageOmitLabelSent 同一 turn 内已发送过图片的降级标签。
const imageOmitLabelSent = "图片已发送过"

// sentImageTracker 记录当前 turn 内已真实发送给模型的图片（key=图片 hash）。
// 仅在 RunLoop 单个 goroutine 内使用，无需加锁。
type sentImageTracker struct {
	sent map[string]bool
}

func newSentImageTracker() *sentImageTracker {
	return &sentImageTracker{sent: map[string]bool{}}
}

// has 报告该图片是否已在本 turn 的前序步骤发送过。
func (t *sentImageTracker) has(key string) bool {
	return t != nil && t.sent[key]
}

// mark 把本 turn 内实际发送过的图片记为已发送。
func (t *sentImageTracker) mark(keys []string) {
	if t == nil {
		return
	}
	for _, k := range keys {
		t.sent[k] = true
	}
}

// dropSentImages 把本 turn 内已发送过的图片（含本次请求内重复出现的同一张）
// 降级为描述/占位文本，返回降级后的消息与本次请求实际附带图片的 hash 列表
// （调用方在请求成功后用它 mark，保证重试/失败不会提前丢图）。
func dropSentImages(messages []provider.ModelMessage, tracker *sentImageTracker, desc imageDescriber) ([]provider.ModelMessage, []string) {
	var sentNow []string
	if len(messages) == 0 {
		return messages, sentNow
	}

	// 请求内查重：本 turn 前序步骤已发送的 + 本次请求内先出现的。
	seen := map[string]bool{}
	if tracker != nil {
		for k := range tracker.sent {
			seen[k] = true
		}
	}

	out := make([]provider.ModelMessage, len(messages))
	copy(out, messages)
	for i := range out {
		m := &out[i]
		if len(m.Images) == 0 {
			continue
		}
		var keep, dropped []provider.MessageImage
		for _, img := range m.Images {
			key := imageCacheKey(img)
			if seen[key] {
				dropped = append(dropped, img)
				continue
			}
			seen[key] = true
			keep = append(keep, img)
			sentNow = append(sentNow, key)
		}
		if len(dropped) == 0 {
			continue
		}
		m.Images = keep
		var content string
		if m.Content != nil {
			_ = json.Unmarshal(m.Content, &content)
		}
		ph := placeholderForOmittedImages(dropped, desc, imageOmitLabelSent)
		if content == "" {
			content = ph
		} else {
			content = content + "\n\n" + ph
		}
		m.Content, _ = json.Marshal(content)
	}
	return out, sentNow
}
