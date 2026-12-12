package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/provider"
)

// 图片描述：为历史图片生成一次性文字描述，供 dropStaleImages 把旧图降级为
// 「描述文本」而非纯占位符——视觉 token 归零的同时保留图内信息（报错文本、
// 代码、图表含义），后续轮次模型仍能回答关于图片的追问。
//
// 缓存为进程内、按图片内容 hash：描述定稿后不再变化（KV cache 友好，与
// reasoningCompCache 同策略）；LLM 失败定稿为空占位、不重试。

const (
	// imageDescMaxRunes 描述长度上限（提示词约束）。
	imageDescMaxRunes = 200
	// imageDescTimeout 描述生成超时。
	imageDescTimeout = 45 * time.Second
)

// imageDescCache 进程内图片描述缓存。key=图片内容 hash。
type imageDescCache struct {
	mu        sync.Mutex
	entries   map[string]string // 定稿描述（可能为空串=失败定稿）
	finalized map[string]bool  // 已定稿不再重试
	inflight  map[string]bool  // 生成在途
}

var imageDescs = &imageDescCache{
	entries:   map[string]string{},
	finalized: map[string]bool{},
	inflight:  map[string]bool{},
}

// imageCacheKey 按媒体类型+内容计算 hash。
func imageCacheKey(img provider.MessageImage) string {
	h := sha256.New()
	h.Write([]byte(img.MediaType))
	h.Write([]byte{0})
	h.Write([]byte(img.Data))
	return hex.EncodeToString(h.Sum(nil))[:32]
}

// get 返回定稿描述。ok=false 表示尚未定稿。
func (c *imageDescCache) get(key string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.finalized[key] {
		return "", false
	}
	return c.entries[key], true
}

// beginLLM 尝试开始一次生成任务。false=已定稿或已在途。
func (c *imageDescCache) beginLLM(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.finalized[key] || c.inflight[key] {
		return false
	}
	c.inflight[key] = true
	return true
}

func (c *imageDescCache) endLLM(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.inflight, key)
}

// putFinal 定稿描述（成功）。
func (c *imageDescCache) putFinal(key, desc string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[key] = desc
	c.finalized[key] = true
	delete(c.inflight, key)
}

// markFinal 定稿为空占位（失败，不重试）。
func (c *imageDescCache) markFinal(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.finalized[key] = true
	delete(c.inflight, key)
}

// imageDescriber dropStaleImages 依赖的最小接口：查询描述、调度异步生成。
type imageDescriber interface {
	Describe(img provider.MessageImage) string
	Schedule(img provider.MessageImage)
}

// llmImageDescriber 基于会话模型（必须支持视觉）的实现。
type llmImageDescriber struct {
	lr    *LoopRunner
	p     provider.Provider
	model string
	sched func(img provider.MessageImage, key string) // 异步调度钩子（测试可注入）
}

// imageDescriberFor 返回当前会话的描述器。p/model 为空时返回 nil，
// dropStaleImages 将退化为纯占位文本。
func (lr *LoopRunner) imageDescriberFor(p provider.Provider, chatModelID string) imageDescriber {
	if p == nil || chatModelID == "" {
		return nil
	}
	return &llmImageDescriber{lr: lr, p: p, model: chatModelID}
}

func (d *llmImageDescriber) Describe(img provider.MessageImage) string {
	desc, ok := imageDescs.get(imageCacheKey(img))
	if !ok {
		return ""
	}
	return desc
}

func (d *llmImageDescriber) Schedule(img provider.MessageImage) {
	key := imageCacheKey(img)
	if !imageDescs.beginLLM(key) {
		return
	}
	if d.sched != nil {
		d.sched(img, key)
		return
	}
	go func() {
		defer imageDescs.endLLM(key)
		// 与会话生命周期解耦：会话取消后描述跑完写缓存也无害。
		ctx, cancel := context.WithTimeout(context.Background(), imageDescTimeout)
		defer cancel()
		desc, err := d.lr.llmDescribeImage(ctx, d.p, d.model, img)
		if err != nil || strings.TrimSpace(desc) == "" {
			if err != nil {
				slog.Warn("image description failed, keeping placeholder",
					"model", d.model, "err", err)
			}
			imageDescs.markFinal(key)
			return
		}
		imageDescs.putFinal(key, strings.TrimSpace(desc))
	}()
}

// llmDescribeImage 用会话模型（视觉能力有保证，不用 summarizer 选型——摘要
// 模型可能不支持图片输入）生成 ≤200 字中文描述，保留图内文字/代码/报错/数值。
func (lr *LoopRunner) llmDescribeImage(ctx context.Context, p provider.Provider, chatModelID string, img provider.MessageImage) (string, error) {
	prompt := fmt.Sprintf(
		"请用简体中文描述这张图片（不超过 %d 字）。保留图片中的关键信息："+
			"文字内容（报错信息、标题、标签）、代码或数据（原样摘录关键片段）、"+
			"图表/界面的结构与含义。不要输出客套话，只输出描述本身。",
		imageDescMaxRunes)
	promptJSON, _ := json.Marshal(prompt)

	req := provider.StreamRequest{
		Model:     chatModelID,
		BaseSystem: "你是一个精确的图片描述生成器，为后续对话保留图片的关键信息。使用简体中文撰写。",
		Messages: []provider.ModelMessage{
			{
				Role:    "user",
				Content: promptJSON,
				Images:  []provider.MessageImage{img},
			},
		},
		Abort: ctx,
	}
	ch, err := p.StreamChat(ctx, req)
	if err != nil {
		return "", err
	}
	var desc strings.Builder
	for evt := range ch {
		switch evt.Type {
		case provider.EventTextDelta:
			desc.WriteString(evt.Text)
		case provider.EventError:
			return "", fmt.Errorf("%s", evt.Error)
		}
	}
	if desc.Len() == 0 {
		return "", fmt.Errorf("empty image description")
	}
	return desc.String(), nil
}
