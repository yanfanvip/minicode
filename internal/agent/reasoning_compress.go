package agent

// 长思考分级压缩（发送侧 reasoning_content 回传前使用）。
//
// 目标：对超过 500 字的思考内容在回传给上游前做分级压缩，降低上下文占用：
//  1. 启发式瘦身：删除 fenced 代码块、超长 ASCII dump 串、折叠多余空行；
//  2. 瘦身后 ≤2000 字直接使用瘦身版；
//  3. 仍 >2000 字做双端保留截断（保开头推理起点 + 尾部结论）；
//  4. 原文 >5000 字时截断丢语义太重，异步调用 LLM 生成要点摘要并"一次性定稿"
//     覆盖缓存（失败则定稿为启发式版，不再重试）。
//
// KV cache 约束（见 convertMessages 尾注）：历史必须 byte-stable。本模块保证
// 同一进程内同一思考文本的压缩结果只可能升级一次（启发式版 → LLM 摘要版），
// 定稿后不再变化；LLM 摘要在思考落库后异步预热，通常在下一轮请求组装前就绪。
// 落库与前端显示始终是原文，压缩只作用于发送侧。
//
// 压缩结果按内容 hash 缓存在进程内（重启后重新启发式压缩，确定性一致）。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/prasenjeet-symon/minicode/internal/provider"
)

const (
	// reasoningCompressTriggerRunes 触发压缩的最小思考长度（字数）。
	reasoningCompressTriggerRunes = 500
	// reasoningCompressTargetRunes 启发式压缩的目标长度上限（字数）。
	reasoningCompressTargetRunes = 2000
	// reasoningLLMSummaryTriggerRunes 原文超过该长度时启发式截断丢语义太重，
	// 触发异步 LLM 摘要。
	reasoningLLMSummaryTriggerRunes = 5000
	// reasoningLLMSummaryTargetRunes LLM 摘要的目标长度（字数）。
	reasoningLLMSummaryTargetRunes = 400
)

// reasoningCompressCache 进程内压缩结果缓存。entries 存当前回传版本
// （先启发式版，LLM 摘要就绪后一次性升级）；finalized 标记该条目已定稿
// 不再允许升级；inflight 防止同一文本并发重复发起 LLM 摘要。
type reasoningCompressCache struct {
	mu        sync.Mutex
	entries   map[string]string
	finalized map[string]bool
	inflight  map[string]bool
}

var reasoningCompCache = &reasoningCompressCache{
	entries:   map[string]string{},
	finalized: map[string]bool{},
	inflight:  map[string]bool{},
}

func reasoningCacheKey(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func (c *reasoningCompressCache) get(key string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.entries[key]
	return v, ok
}

// putHeuristic 写入启发式版本（未定稿，可被 LLM 摘要升级）。
func (c *reasoningCompressCache) putHeuristic(key, text string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.entries[key]; !ok {
		c.entries[key] = text
	}
}

// putFinal 写入 LLM 摘要版本并定稿。
func (c *reasoningCompressCache) putFinal(key, text string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[key] = text
	c.finalized[key] = true
}

// markFinal 保持现有版本并定稿（LLM 摘要失败时调用，不再重试）。
func (c *reasoningCompressCache) markFinal(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.finalized[key] = true
}

// beginLLM 尝试开始一次 LLM 摘要任务。返回 false 表示已定稿或已在途。
func (c *reasoningCompressCache) beginLLM(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.finalized[key] || c.inflight[key] {
		return false
	}
	c.inflight[key] = true
	return true
}

func (c *reasoningCompressCache) endLLM(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.inflight, key)
}

// compressReasoningForReplay 发送侧入口：对单条思考文本做分级压缩。
// ≤500 字原样返回；命中缓存返回缓存版本；否则做确定性启发式压缩并缓存。
func compressReasoningForReplay(text string) string {
	if text == "" || utf8.RuneCountInString(text) <= reasoningCompressTriggerRunes {
		return text
	}
	key := reasoningCacheKey(text)
	if v, ok := reasoningCompCache.get(key); ok {
		return v
	}
	out := compressReasoningHeuristic(text)
	reasoningCompCache.putHeuristic(key, out)
	return out
}

// compressReasoningHeuristic 纯确定性启发式压缩：瘦身 → 超长则双端截断。
func compressReasoningHeuristic(text string) string {
	slim := stripReasoningNoise(text)
	if utf8.RuneCountInString(slim) <= reasoningCompressTargetRunes {
		return slim
	}
	return truncateReasoningDualEnded(slim, reasoningCompressTargetRunes)
}

var (
	// 成对的 fenced code block：仅识别行首（允许缩进）的 ``` 围栏行，非贪婪
	// 配对。避免把行中出现的三反引号（如「用 ``` 包住」）误当围栏起点吞掉
	// 大段思考内容。(?:\A|\n) 保证起点前是文本边界或换行（Go 的 (?m)^ 在
	// 无前导换行的字符串开头也会成立，但中间的非行首 ``` 不会命中）。
	reasoningFencedBlock = regexp.MustCompile("(?s)(?m)(?:\\A|\\n)[ \\t]*```.*?(?:\\n|^)[ \\t]*```")
	// 文本末尾未闭合的 ``` 块：同样限定行首围栏起点。
	reasoningOpenFence = regexp.MustCompile("(?s)(?m)(?:\\A|\\n)[ \\t]*```.*\\z")
	// CJK 字符（中日韩表意文字/假名），用于区分「代码块残骸」与「自然语言续文」。
	cjkRuneRe = regexp.MustCompile(`[\p{Han}\p{Hiragana}\p{Katakana}]`)
	// 连续 300+ 可打印 ASCII（base64/URL/hash 等 dump 串），中文不受影响。
	reasoningLongDump = regexp.MustCompile("[\\x21-\\x7e]{300,}")
	// 3 个以上连续换行。
	reasoningBlankRuns = regexp.MustCompile("\n{3,}")
	// 行尾空白。
	reasoningTrailingSpace = regexp.MustCompile("(?m)[ \t]+$")
)

// stripReasoningNoise 删除思考中的代码块与 dump 串、折叠空白，保留推理文字。
func stripReasoningNoise(text string) string {
	out := reasoningFencedBlock.ReplaceAllString(text, "\n[代码块已省略]\n")
	out = reasoningOpenFence.ReplaceAllStringFunc(out, func(match string) string {
		// 未闭合围栏不能无条件吞到文末：思考里行首的孤立 ```（如「用 ``` 包住」
		// 换行书写）其后往往还有大量推理文字，整段删掉会让思考在 ``` 处「戛然而止」。
		// 仅当围栏起点之后的内容像代码/数据（CJK 占比低）时才按未闭合代码块删除；
		// 中文占主体说明是自然语言续文，保留原样（宁可少删，不可吞掉推理文字）。
		rest := match
		if i := strings.IndexByte(match, '`'); i >= 0 {
			rest = match[i:]
		}
		// 跳过围栏行本体（``` 及可选语言标记），只看其后内容。
		if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
			rest = rest[nl+1:]
		} else {
			rest = ""
		}
		if looksLikeProse(rest) {
			return match
		}
		return "\n[代码块已省略]\n"
	})
	out = reasoningLongDump.ReplaceAllString(out, "[长串已省略]")
	out = reasoningTrailingSpace.ReplaceAllString(out, "")
	out = reasoningBlankRuns.ReplaceAllString(out, "\n\n")
	return strings.TrimSpace(out)
}

// looksLikeProse 判断文本是否以自然语言为主：CJK 字符占非空白字符 10% 以上
// 视为推理文字（应保留），否则视为代码/数据残骸（可删）。中文推理即使混有少量
// 标识符/英文术语也远超阈值；纯代码（含少量中文注释）通常低于阈值——但注释
// 密集的代码块被保留也无害（多占一点上下文，不丢推理语义）。
func looksLikeProse(s string) bool {
	nonSpace := 0
	for _, r := range s {
		if !unicode.IsSpace(r) {
			nonSpace++
		}
	}
	if nonSpace == 0 {
		return false
	}
	cjk := len(cjkRuneRe.FindAllString(s, -1))
	return cjk*10 >= nonSpace // cjk/nonSpace >= 0.1
}

// truncateReasoningDualEnded 双端保留截断：保留开头推理起点与尾部结论，
// 中间以占位符替代。按 rune 切割保证 UTF-8 边界。
func truncateReasoningDualEnded(text string, maxRunes int) string {
	r := []rune(text)
	if len(r) <= maxRunes {
		return text
	}
	sep := "\n…（中间推理已省略）…\n"
	budget := maxRunes - utf8.RuneCountInString(sep)
	if budget < 2 {
		return text
	}
	head := budget * 3 / 10
	tail := budget - head
	return string(r[:head]) + sep + string(r[len(r)-tail:])
}

// scheduleReasoningSummary 思考落库后调用：原文超过阈值时异步生成 LLM 要点
// 摘要并一次性定稿进缓存，供后续轮回传压缩复用。fire-and-forget，失败定稿为
// 启发式版。
func (lr *LoopRunner) scheduleReasoningSummary(ctx context.Context, p provider.Provider, chatModelID, text string) {
	if p == nil || chatModelID == "" || text == "" {
		return
	}
	if utf8.RuneCountInString(text) <= reasoningLLMSummaryTriggerRunes {
		return
	}
	key := reasoningCacheKey(text)
	if !reasoningCompCache.beginLLM(key) {
		return
	}
	go func() {
		defer reasoningCompCache.endLLM(key)
		// 与会话生命周期解耦：会话取消后摘要跑完写缓存也无害。
		sumCtx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		summary, err := lr.summarizeReasoning(sumCtx, p, chatModelID, text)
		if err != nil || strings.TrimSpace(summary) == "" {
			if err != nil {
				slog.Warn("reasoning LLM summary failed, keeping heuristic version",
					"model", chatModelID, "err", err)
			}
			reasoningCompCache.markFinal(key)
			return
		}
		reasoningCompCache.putFinal(key, strings.TrimSpace(summary))
	}()
}

// summarizeReasoning 用摘要模型（设置指定优先，否则 selectSummarizerModel 启发式，
// 失败回退会话模型）把长思考压缩为要点摘要。
func (lr *LoopRunner) summarizeReasoning(ctx context.Context, p provider.Provider, chatModelID, text string) (string, error) {
	summaryModel := lr.summarizerModelOverride()
	if summaryModel == "" {
		summaryModel = selectSummarizerModel(p.ID(), chatModelID)
	}
	summaryProvider := p
	if summaryModel != chatModelID {
		if lr.Registry == nil {
			summaryModel = chatModelID
		} else if sp := lr.Registry.ResolveProvider(summaryModel); sp != nil {
			summaryProvider = sp
		} else {
			summaryModel = chatModelID
		}
	}

	prompt := fmt.Sprintf(
		"请把以下模型思考过程压缩为要点摘要（不超过 %d 字）：保留关键假设、判断依据"+
			"与最终结论；删除试错过程、重复内容与代码。用简体中文输出。\n\n%s",
		reasoningLLMSummaryTargetRunes, text)
	promptJSON, _ := json.Marshal(prompt)

	req := provider.StreamRequest{
		Model: summaryModel,
		BaseSystem: "你是一个精确的技术思考摘要生成器。输出简洁的要点摘要，" +
			"保留推理链中影响结论的关键信息。使用简体中文撰写。",
		Messages: []provider.ModelMessage{
			{Role: "user", Content: promptJSON},
		},
		Abort: ctx,
	}
	ch, err := summaryProvider.StreamChat(ctx, req)
	if err != nil {
		return "", err
	}
	var summary strings.Builder
	for evt := range ch {
		switch evt.Type {
		case provider.EventTextDelta:
			summary.WriteString(evt.Text)
		case provider.EventError:
			return "", fmt.Errorf("%s", evt.Error)
		}
	}
	return summary.String(), nil
}
