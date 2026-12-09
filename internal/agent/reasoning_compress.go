package agent

// 长思考分级压缩（发送侧 reasoning_content 回传前使用）。
//
// 目标：对超过 500 字的思考内容在回传给上游前做分级压缩，降低上下文占用：
//  1. 启发式瘦身：删除超过 10 行的 fenced 代码块（任意语言）、超长 ASCII dump
//     串、折叠多余空行；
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
	// reasoningFenceMinStrippedLines 代码块正文超过该行数才删除（≤10 行的短
	// 代码块原样保留）。
	reasoningFenceMinStrippedLines = 10
	// reasoningCodeBlockPlaceholder 被删除代码块的占位标记。
	reasoningCodeBlockPlaceholder = "[代码块已省略]"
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
	// 连续 300+ 可打印 ASCII（base64/URL/hash 等 dump 串），中文不受影响。
	reasoningLongDump = regexp.MustCompile("[\\x21-\\x7e]{300,}")
	// 3 个以上连续换行。
	reasoningBlankRuns = regexp.MustCompile("\n{3,}")
	// 行尾空白。
	reasoningTrailingSpace = regexp.MustCompile("(?m)[ \t]+$")
)

// fenceRun 解析行首围栏：返回围栏字符（` 或 ~）、连续长度，以及该行去掉围栏后
// 是否只剩空白（即「只有围栏」的闭合行）。行首允许缩进；不足 3 个字符不算围栏。
func fenceRun(line string) (ch byte, n int, only bool) {
	s := strings.TrimLeft(line, " \t")
	if s == "" || (s[0] != '`' && s[0] != '~') {
		return 0, 0, false
	}
	ch = s[0]
	for n < len(s) && s[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0, false
	}
	return ch, n, strings.TrimSpace(s[n:]) == ""
}

// stripReasoningCodeBlocks 删除 fenced 代码块（``` 或 ~~~，语言标记不限：
// go/sql/python/node/javascript/typescript/java/c/cpp/rust/bash 等一律按同一
// 规则处理），但只删正文行数超过 reasoningFenceMinStrippedLines 的块——短
// 代码块信息密度高、占用小，原样保留。
func stripReasoningCodeBlocks(text string) string {
	if !strings.Contains(text, "```") && !strings.Contains(text, "~~~") {
		return text
	}
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	for i := 0; i < len(lines); i++ {
		ch, n, _ := fenceRun(lines[i])
		if ch == 0 {
			out = append(out, lines[i])
			continue
		}
		// 起始围栏行：向后寻找配对闭合行（同字符且长度不短于起始围栏，兼容
		// ```` 包裹内含 ``` 的嵌套写法）。
		closeIdx := -1
		for j := i + 1; j < len(lines); j++ {
			c2, n2, only := fenceRun(lines[j])
			if only && c2 == ch && n2 >= n {
				closeIdx = j
				break
			}
		}
		if closeIdx >= 0 {
			if closeIdx-i-1 > reasoningFenceMinStrippedLines {
				out = append(out, reasoningCodeBlockPlaceholder)
			} else {
				out = append(out, lines[i:closeIdx+1]...)
			}
			i = closeIdx
			continue
		}
		// 未闭合围栏（思考被截断或模型忘记闭合）：不能无条件吞到文末——思考里
		// 行首的孤立 ``` 之后往往还有大量推理文字。按行扫描出属于代码/数据的
		// 前缀（遇到自然语言行即止），只有前缀超过行数阈值才删除，其后的推理
		// 文字原样保留（宁可少删，不可吞掉推理）。
		end, codeLines := unclosedFenceBodyEnd(lines, i+1)
		if codeLines > reasoningFenceMinStrippedLines {
			out = append(out, reasoningCodeBlockPlaceholder)
		} else {
			out = append(out, lines[i:end]...)
		}
		i = end - 1
	}
	return strings.Join(out, "\n")
}

// unclosedFenceBodyEnd 从 start 行开始扫描未闭合代码块的正文，返回正文结束
// 位置（不含）与其中的代码行数：空行视为块内延续，遇到自然语言行或另一处
// 围栏行即终止（该行不属于代码块）。
func unclosedFenceBodyEnd(lines []string, start int) (end, codeLines int) {
	end = start
	for j := start; j < len(lines); j++ {
		if strings.TrimSpace(lines[j]) == "" {
			continue
		}
		if ch, _, _ := fenceRun(lines[j]); ch != 0 {
			break
		}
		if lineLooksProse(lines[j]) {
			break
		}
		codeLines++
		end = j + 1
	}
	return end, codeLines
}

// stripReasoningNoise 删除思考中的长代码块与 dump 串、折叠空白，保留推理文字。
func stripReasoningNoise(text string) string {
	out := stripReasoningCodeBlocks(text)
	out = reasoningLongDump.ReplaceAllString(out, "[长串已省略]")
	out = reasoningTrailingSpace.ReplaceAllString(out, "")
	out = reasoningBlankRuns.ReplaceAllString(out, "\n\n")
	return strings.TrimSpace(out)
}

// reasoningCodeSymbols 代码/数据行常见的 ASCII 符号；行内出现任一符号即视为
// 代码行（含 `//`、`#` 注释），中文句读（，。：；）不在其中。
const reasoningCodeSymbols = "{}()[]<>;=+*/\\|&%$#@\"'`_"

// isCJK 判断是否为中日韩表意文字/假名。
func isCJK(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana)
}

// lineLooksProse 判断单行是否更像自然语言推理文字：CJK 占非空白字符 10% 以上
// 且行内没有代码符号。中文推理即使混有少量标识符/英文术语也远超阈值；代码行
// （含中文注释、赋值/括号等符号）判为非 prose。纯英文句子无 CJK 会被当作代码
// 行——未闭合残骸块宁可多删几行数据，也不吞掉整段中文推理。
func lineLooksProse(line string) bool {
	nonSpace, cjk := 0, 0
	for _, r := range line {
		if unicode.IsSpace(r) {
			continue
		}
		nonSpace++
		if isCJK(r) {
			cjk++
		}
		if r < 128 && strings.ContainsRune(reasoningCodeSymbols, r) {
			return false
		}
	}
	if nonSpace == 0 {
		return false
	}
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
