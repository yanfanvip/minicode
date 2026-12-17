package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/provider"
)

func resetImageDescCache() {
	imageDescs.mu.Lock()
	defer imageDescs.mu.Unlock()
	imageDescs.entries = map[string]string{}
	imageDescs.finalized = map[string]bool{}
	imageDescs.inflight = map[string]bool{}
}

type fakeDescriber struct {
	descs     map[string]string
	scheduled []string
}

func (f *fakeDescriber) Describe(img provider.MessageImage) string { return f.descs[imageCacheKey(img)] }
func (f *fakeDescriber) Schedule(img provider.MessageImage) {
	f.scheduled = append(f.scheduled, imageCacheKey(img))
}

// 有描述的旧图降级为描述文本、无描述的调度生成并用占位。
func TestDropStaleImages_UsesDescriptionWhenReady(t *testing.T) {
	imgA := provider.MessageImage{MediaType: "image/png", Data: "imgA-data"}
	imgB := provider.MessageImage{MediaType: "image/png", Data: "imgB-data"}
	fake := &fakeDescriber{descs: map[string]string{imageCacheKey(imgA): "报错截图：NullPointerException at Foo.bar"}}

	content, _ := json.Marshal("这是那张图")
	msgs := []provider.ModelMessage{
		{Role: "user", Content: content, Images: []provider.MessageImage{imgA, imgB}}, // 0: 旧 turn
		{Role: "assistant", Content: jsonText("收到")},
		{Role: "user", Content: jsonText("最新问题"), Images: []provider.MessageImage{imgA}}, // 2: 受保护
	}
	out := dropStaleImages(msgs, 1, fake)

	if len(out[0].Images) != 0 {
		t.Fatalf("旧图应被移除, got %d", len(out[0].Images))
	}
	var text string
	_ = json.Unmarshal(out[0].Content, &text)
	if !strings.Contains(text, "NullPointerException at Foo.bar") {
		t.Fatalf("应包含图片描述, got %q", text)
	}
	if !strings.Contains(text, "描述生成中") {
		t.Fatalf("未就绪的图应有占位提示, got %q", text)
	}
	if len(fake.scheduled) != 1 || fake.scheduled[0] != imageCacheKey(imgB) {
		t.Fatalf("应只调度缺失描述的 imgB, got %v", fake.scheduled)
	}
	if len(out[2].Images) != 1 {
		t.Fatal("最近 turn 图片应保留")
	}
}

// desc 为 nil 时退化为纯占位（不调度）。
func TestDropStaleImages_NilDescriberPlaceholderOnly(t *testing.T) {
	img := provider.MessageImage{MediaType: "image/png", Data: "x"}
	msgs := []provider.ModelMessage{
		{Role: "user", Images: []provider.MessageImage{img}},
		{Role: "assistant", Content: jsonText("收到")},
		{Role: "user", Content: jsonText("最新问题"), Images: []provider.MessageImage{img}},
	}
	out := dropStaleImages(msgs, 1, nil)
	var text string
	_ = json.Unmarshal(out[0].Content, &text)
	if !strings.Contains(text, "历史图片已省略（1 张") {
		t.Fatalf("应为纯占位文本, got %q", text)
	}
	if strings.Contains(text, "内容描述") {
		t.Fatalf("nil describer 不应出现描述段, got %q", text)
	}
}

// llmDescribeImage 的 LLM 路径：请求带图片、返回描述文本。
func TestLLMDescribeImage_UsesChatModelWithImage(t *testing.T) {
	mock := &reasoningMockProvider{reply: "一张柱状图，展示月度营收增长"}
	lr := &LoopRunner{}
	img := provider.MessageImage{MediaType: "image/png", Data: "fake-png"}
	desc, err := lr.llmDescribeImage(context.Background(), mock, "gpt-4o", img)
	if err != nil {
		t.Fatal(err)
	}
	if desc != "一张柱状图，展示月度营收增长" {
		t.Fatalf("desc = %q", desc)
	}
}

// llmDescribeImage 空回复报错。
func TestLLMDescribeImage_EmptyReplyError(t *testing.T) {
	mock := &reasoningMockProvider{reply: ""}
	lr := &LoopRunner{}
	_, err := lr.llmDescribeImage(context.Background(), mock, "gpt-4o", provider.MessageImage{Data: "x"})
	if err == nil {
		t.Fatal("空描述应报错")
	}
}

// Describe/Schedule 与缓存联动：Schedule 后定稿可 Describe 命中。
func TestLLMImageDescriber_CacheFlow(t *testing.T) {
	resetImageDescCache()
	defer resetImageDescCache()
	mock := &reasoningMockProvider{reply: "UI 截图：设置页包含模型选择下拉框"}
	lr := &LoopRunner{}
	d := &llmImageDescriber{lr: lr, p: mock, model: "gpt-4o"}
	img := provider.MessageImage{MediaType: "image/png", Data: "cache-flow-img"}

	if got := d.Describe(img); got != "" {
		t.Fatalf("未生成时 Describe 应为空, got %q", got)
	}
	d.Schedule(img)
	// 等待异步定稿（缓存 key 相同）。
	key := imageCacheKey(img)
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, ok := imageDescs.get(key); ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("等待描述定稿超时")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := d.Describe(img); !strings.Contains(got, "设置页") {
		t.Fatalf("定稿后 Describe 应命中, got %q", got)
	}
	// 重复 Schedule 不应再次触发（已定稿）。
	d.Schedule(img)
	if len(imageDescs.inflight) != 0 {
		t.Fatal("定稿后不应再有在途任务")
	}
}
