package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/provider"
)

// 同一 turn 内：首次请求附带图片并记录 sentNow；后续请求同一张图降级为占位。
func TestDropSentImages_SameTurnOnlySentOnce(t *testing.T) {
	img := provider.MessageImage{MediaType: "image/png", Data: "user-upload"}
	content, _ := json.Marshal("看这张图")
	msgs := []provider.ModelMessage{
		{Role: "user", Content: content, Images: []provider.MessageImage{img}},
		{Role: "assistant", Content: jsonText("收到")},
	}
	tracker := newSentImageTracker()

	out1, sent1 := dropSentImages(msgs, tracker, nil)
	if len(out1[0].Images) != 1 {
		t.Fatalf("首次请求应附带图片, got %d", len(out1[0].Images))
	}
	if len(sent1) != 1 || sent1[0] != imageCacheKey(img) {
		t.Fatalf("应记录本次发送的图片 hash, got %v", sent1)
	}
	// 入参不应被修改。
	if len(msgs[0].Images) != 1 {
		t.Fatal("不得修改入参消息")
	}

	// 响应采纳后记为已发送；下一个 step 重建消息时同一张图降级。
	tracker.mark(sent1)
	out2, sent2 := dropSentImages(msgs, tracker, nil)
	if len(out2[0].Images) != 0 {
		t.Fatalf("同 turn 已发送过的图片不应重发, got %d", len(out2[0].Images))
	}
	if len(sent2) != 0 {
		t.Fatalf("本轮没有新图附带, got %v", sent2)
	}
	var text string
	if err := json.Unmarshal(out2[0].Content, &text); err != nil {
		t.Fatalf("content invalid: %v", err)
	}
	if !strings.Contains(text, imageOmitLabelSent) || !strings.Contains(text, "看这张图") {
		t.Fatalf("应保留原文并追加占位, got %q", text)
	}
}

// read 工具图片（role=tool 的 Images）同样只发送一次，后续 step 降级。
func TestDropSentImages_ToolImagesAlsoOnce(t *testing.T) {
	imgA := provider.MessageImage{MediaType: "image/png", Data: "read-img-1"}
	imgB := provider.MessageImage{MediaType: "image/png", Data: "read-img-2"}
	content, _ := json.Marshal(`{"content":"Rendered image(s)"}`)
	msgs := []provider.ModelMessage{
		{Role: "user", Content: jsonText("读一下这两张截图")},
		{Role: "tool", ToolCallID: "call_1", Name: "read", Content: content, Images: []provider.MessageImage{imgA}},
		{Role: "tool", ToolCallID: "call_2", Name: "read", Content: content, Images: []provider.MessageImage{imgB}},
	}
	tracker := newSentImageTracker()

	out1, sent1 := dropSentImages(msgs, tracker, nil)
	if len(out1[1].Images) != 1 || len(out1[2].Images) != 1 || len(sent1) != 2 {
		t.Fatalf("工具图首次应附带: images=%d/%d sent=%d", len(out1[1].Images), len(out1[2].Images), len(sent1))
	}

	tracker.mark(sent1)
	out2, sent2 := dropSentImages(msgs, tracker, nil)
	if len(out2[1].Images) != 0 || len(out2[2].Images) != 0 {
		t.Fatal("工具图在后续 step 不应重发")
	}
	if len(sent2) != 0 {
		t.Fatalf("应无新图, got %v", sent2)
	}
	var text string
	if err := json.Unmarshal(out2[1].Content, &text); err != nil {
		t.Fatalf("content invalid: %v", err)
	}
	if !strings.Contains(text, imageOmitLabelSent) {
		t.Fatalf("应追加占位文本, got %q", text)
	}
}

// 后续 step 新出现的图片不受影响：只降级已发送过的旧图。
func TestDropSentImages_KeepsNewImageSameTurn(t *testing.T) {
	imgOld := provider.MessageImage{MediaType: "image/png", Data: "old"}
	imgNew := provider.MessageImage{MediaType: "image/png", Data: "new"}
	tracker := newSentImageTracker()
	tracker.mark([]string{imageCacheKey(imgOld)})

	msgs := []provider.ModelMessage{
		{Role: "user", Images: []provider.MessageImage{imgOld}},
		{Role: "assistant", Content: jsonText("收到")},
		{Role: "tool", ToolCallID: "call_1", Name: "read", Images: []provider.MessageImage{imgNew}},
	}
	out, sent := dropSentImages(msgs, tracker, nil)
	if len(out[0].Images) != 0 {
		t.Fatal("已发送过的旧图应降级")
	}
	if len(out[2].Images) != 1 {
		t.Fatal("本 step 新图应保留并发送")
	}
	if len(sent) != 1 || sent[0] != imageCacheKey(imgNew) {
		t.Fatalf("应只记录新图 hash, got %v", sent)
	}
}

// 同一请求内重复出现的同一张图只发一份，其余降级为占位。
func TestDropSentImages_DedupeWithinRequest(t *testing.T) {
	img := provider.MessageImage{MediaType: "image/png", Data: "dup"}
	msgs := []provider.ModelMessage{
		{Role: "user", Images: []provider.MessageImage{img}},
		{Role: "tool", ToolCallID: "call_1", Name: "read", Images: []provider.MessageImage{img}},
	}
	out, sent := dropSentImages(msgs, newSentImageTracker(), nil)
	if len(out[0].Images) != 1 {
		t.Fatal("首次出现的图片应保留")
	}
	if len(out[1].Images) != 0 {
		t.Fatal("请求内重复的图片应降级")
	}
	if len(sent) != 1 {
		t.Fatalf("应只记录一次 hash, got %v", sent)
	}
}

// 降级文本优先使用已有描述（保语义），未就绪则占位并调度异步生成。
func TestDropSentImages_UsesDescription(t *testing.T) {
	imgA := provider.MessageImage{MediaType: "image/png", Data: "with-desc"}
	imgB := provider.MessageImage{MediaType: "image/png", Data: "no-desc"}
	fake := &fakeDescriber{descs: map[string]string{imageCacheKey(imgA): "报错截图：panic: nil pointer"}}
	tracker := newSentImageTracker()
	tracker.mark([]string{imageCacheKey(imgA), imageCacheKey(imgB)})

	msgs := []provider.ModelMessage{
		{Role: "user", Images: []provider.MessageImage{imgA, imgB}},
	}
	out, _ := dropSentImages(msgs, tracker, fake)
	if len(out[0].Images) != 0 {
		t.Fatal("已发送过的图片应全部降级")
	}
	var text string
	if err := json.Unmarshal(out[0].Content, &text); err != nil {
		t.Fatalf("content invalid: %v", err)
	}
	if !strings.Contains(text, "panic: nil pointer") {
		t.Fatalf("应包含图片描述, got %q", text)
	}
	if !strings.Contains(text, "描述生成中") {
		t.Fatalf("未就绪图片应有占位提示, got %q", text)
	}
	if len(fake.scheduled) != 1 || fake.scheduled[0] != imageCacheKey(imgB) {
		t.Fatalf("应只调度缺失描述的 imgB, got %v", fake.scheduled)
	}
}
