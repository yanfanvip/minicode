package agent

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/prasenjeet-symon/minicode/internal/provider"
)

func resetReasoningCache() {
	reasoningCompCache.mu.Lock()
	defer reasoningCompCache.mu.Unlock()
	reasoningCompCache.entries = map[string]string{}
	reasoningCompCache.finalized = map[string]bool{}
	reasoningCompCache.inflight = map[string]bool{}
}

type reasoningMockProvider struct {
	reply string
	err   error
}

func (m *reasoningMockProvider) ID() string                   { return "mock" }
func (m *reasoningMockProvider) Models() []provider.ModelInfo { return nil }
func (m *reasoningMockProvider) StreamChat(ctx context.Context, req provider.StreamRequest) (<-chan provider.StreamEvent, error) {
	if m.err != nil {
		return nil, m.err
	}
	ch := make(chan provider.StreamEvent, 2)
	ch <- provider.StreamEvent{Type: provider.EventTextDelta, Text: m.reply}
	close(ch)
	return ch, nil
}

func TestCompressReasoning_ShortPassthrough(t *testing.T) {
	resetReasoningCache()
	text := strings.Repeat("短思考", 100) // 300 字
	if got := compressReasoningForReplay(text); got != text {
		t.Fatalf("≤500 字的思考应原样返回，got len=%d", len(got))
	}
}

func TestCompressReasoning_StripsCodeBlocks(t *testing.T) {
	resetReasoningCache()
	code := "\n```go\nfunc main() {\n\tprintln(strings.Repeat(\"x\", 1000))\n}\n```\n"
	text := strings.Repeat("先分析这个函数的行为。", 30) + code + strings.Repeat("结论是按预期工作。", 30)
	got := compressReasoningForReplay(text)
	if strings.Contains(got, "println") || strings.Contains(got, "```") {
		t.Fatalf("代码块应被删除，got: %q", got)
	}
	if !strings.Contains(got, "[代码块已省略]") {
		t.Fatalf("应有代码块占位标记，got: %q", got)
	}
}

// 行中（非行首）出现的 ``` 不是围栏，不应把其后内容吞成占位符。
func TestCompressReasoning_InlineTripleBacktickNotFence(t *testing.T) {
	resetReasoningCache()
	text := strings.Repeat("说明内容。", 100) + "用 ``` 包住代码" + strings.Repeat("继续说明。", 100)
	got := compressReasoningForReplay(text)
	if !strings.Contains(got, "包住代码") {
		t.Fatalf("行中 ``` 不应触发围栏删除，got: %q", got)
	}
}

func TestCompressReasoning_OpenFenceRemoved(t *testing.T) {
	resetReasoningCache()
	text := strings.Repeat("推理中。", 150) + "\n```python\nprint(1)\nprint(2)\nprint(3)\n"
	got := compressReasoningForReplay(text)
	if strings.Contains(got, "print") {
		t.Fatalf("未闭合代码块应被删除，got: %q", got)
	}
}

// 行首孤立 ```（无闭合）其后是自然语言续文时不得吞尾：思考里模型写
// 「用 ``` 包住代码」换行书写后继续推理，其后推理文字必须保留，
// 否则回传思考会在 ``` 处戛然而止。
func TestCompressReasoning_OpenFenceProseTailKept(t *testing.T) {
	resetReasoningCache()
	text := strings.Repeat("先分析这个函数的行为。", 30) +
		"\n```\n注意：输出时用三个反引号包裹代码块。\n继续推理第二段。\n结论是按预期工作。\n" +
		strings.Repeat("还有补充验证。", 30)
	got := compressReasoningForReplay(text)
	if !strings.Contains(got, "注意：输出时用三个反引号包裹代码块") {
		t.Fatalf("孤立 ``` 后的自然语言续文应保留，got: %q", got)
	}
	if !strings.Contains(got, "结论是按预期工作") {
		t.Fatalf("续文尾部推理文字应保留，got: %q", got)
	}
}

// 裸 ```（无语言标记）未闭合、其后是纯代码/数据残骸时仍按未闭合块删除。
func TestCompressReasoning_OpenFenceBareCodeTailRemoved(t *testing.T) {
	resetReasoningCache()
	text := strings.Repeat("推理中。", 150) + "\n```\nvar x = compute(a1, b2, c3);\nresult = x + 42;\n"
	got := compressReasoningForReplay(text)
	if strings.Contains(got, "compute") || strings.Contains(got, "result") {
		t.Fatalf("裸 ``` 未闭合代码残骸应被删除，got: %q", got)
	}
}

func TestCompressReasoning_LongDumpRemoved(t *testing.T) {
	resetReasoningCache()
	dump := strings.Repeat("A1b2", 100) // 400 可打印 ASCII
	text := strings.Repeat("这里有异常堆栈。", 50) + dump + strings.Repeat("继续推理。", 50)
	got := compressReasoningForReplay(text)
	if strings.Contains(got, "A1b2A1b2A1b2") {
		t.Fatalf("长 ASCII dump 应被删除，got: %q", got)
	}
}

func TestCompressReasoning_ChineseNotStripped(t *testing.T) {
	resetReasoningCache()
	// 400+ 连续中文无空格是正常行文，不应被 dump 规则误删。
	long := strings.Repeat("中文", 300)
	got := compressReasoningForReplay(long + strings.Repeat("继续", 100))
	if !strings.Contains(got, "中文中文中文") {
		t.Fatalf("连续中文不应被误删，got: %q", got)
	}
}

func TestCompressReasoning_TruncatesLong(t *testing.T) {
	resetReasoningCache()
	text := strings.Repeat("假设一，然后验证。", 600) // 5400 字
	got := compressReasoningForReplay(text)
	if n := utf8.RuneCountInString(got); n > reasoningCompressTargetRunes {
		t.Fatalf("截断后应 ≤%d 字，got %d", reasoningCompressTargetRunes, n)
	}
	if !strings.Contains(got, "…（中间推理已省略）…") {
		t.Fatalf("应含中间省略标记，got: %q", got)
	}
	if !strings.HasPrefix(got, "假设一") {
		t.Fatalf("应保留开头，got: %q", got)
	}
}

func TestTruncateReasoningDualEnded_UTF8Valid(t *testing.T) {
	text := strings.Repeat("汉字混合abc", 1000)
	got := truncateReasoningDualEnded(text, 200)
	if !utf8.ValidString(got) {
		t.Fatal("截断结果必须是合法 UTF-8")
	}
	if n := utf8.RuneCountInString(got); n > 200 {
		t.Fatalf("应 ≤200 字，got %d", n)
	}
}

func TestCompressReasoning_CacheStable(t *testing.T) {
	resetReasoningCache()
	text := strings.Repeat("步骤推理一二三。", 1000)
	first := compressReasoningForReplay(text)
	second := compressReasoningForReplay(text)
	if first != second {
		t.Fatal("同一文本的压缩结果必须 byte-stable（KV cache 前缀稳定）")
	}
}

func waitFinalized(t *testing.T, key string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		reasoningCompCache.mu.Lock()
		done := reasoningCompCache.finalized[key]
		reasoningCompCache.mu.Unlock()
		if done {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("等待 LLM 摘要定稿超时")
}

func TestScheduleReasoningSummary_UpgradeFinalizes(t *testing.T) {
	resetReasoningCache()
	text := strings.Repeat("深度推理内容。", 4000) // 16000 字 > 5000 触发
	key := reasoningCacheKey(text)

	lr := &LoopRunner{}
	mock := &reasoningMockProvider{reply: "要点摘要：结论A，依据B。\n"}
	lr.scheduleReasoningSummary(context.Background(), mock, "mock-model", text)
	waitFinalized(t, key)

	got, ok := reasoningCompCache.get(key)
	if !ok || got != "要点摘要：结论A，依据B。" {
		t.Fatalf("定稿后应为 LLM 摘要（TrimSpace），got %q ok=%v", got, ok)
	}
	// 已定稿，不得再次发起升级。
	if reasoningCompCache.beginLLM(key) {
		t.Fatal("定稿后 beginLLM 应拒绝")
	}
	// 发送侧入口应命中 LLM 版缓存。
	if out := compressReasoningForReplay(text); out != "要点摘要：结论A，依据B。" {
		t.Fatalf("回传应使用 LLM 摘要版，got %q", out)
	}
}

func TestScheduleReasoningSummary_FailureKeepsHeuristic(t *testing.T) {
	resetReasoningCache()
	text := strings.Repeat("长推理内容。", 4000)
	key := reasoningCacheKey(text)

	// 先固化启发式版本（发送侧入口）。
	heuristic := compressReasoningForReplay(text)

	lr := &LoopRunner{}
	mock := &reasoningMockProvider{err: errors.New("boom")}
	lr.scheduleReasoningSummary(context.Background(), mock, "mock-model", text)
	waitFinalized(t, key)

	got, _ := reasoningCompCache.get(key)
	if got != heuristic {
		t.Fatalf("LLM 失败应保持启发式版，got %q", got)
	}
	if reasoningCompCache.beginLLM(key) {
		t.Fatal("失败定稿后不得重试")
	}
}

func TestScheduleReasoningSummary_SkipsShort(t *testing.T) {
	resetReasoningCache()
	text := strings.Repeat("短推理。", 100) // 400 字 ≤ 5000
	key := reasoningCacheKey(text)

	lr := &LoopRunner{}
	mock := &reasoningMockProvider{reply: "不应被调用"}
	lr.scheduleReasoningSummary(context.Background(), mock, "mock-model", text)
	// 未触发 LLM：key 不在 inflight 且未定稿。
	if reasoningCompCache.beginLLM(key) == false {
		t.Fatal("短思考不应占用 LLM 摘要队列")
	}
}

func TestEstimateMessageTokens_CountsReasoning(t *testing.T) {
	base := provider.ModelMessage{Role: "assistant"}
	withReasoning := provider.ModelMessage{
		Role:      "assistant",
		Reasoning: strings.Repeat("推理内容abc", 100),
	}
	if estimateMessageTokens(withReasoning) <= estimateMessageTokens(base) {
		t.Fatal("estimateMessageTokens 必须计入 Reasoning 字段")
	}
}
