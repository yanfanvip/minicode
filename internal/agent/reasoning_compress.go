package agent

// 长思考启发式压缩（发送侧 reasoning_content 回传前使用）。
//
// 目标：对超过 500 字的思考内容在回传给上游前做确定性压缩，降低上下文占用：
//  1. 启发式瘦身：删除超过 10 行的 fenced 代码块（任意语言）、超长 ASCII dump
//     串、折叠多余空行；
//  2. 瘦身后 ≤2000 字直接使用瘦身版；
//  3. 仍 >2000 字做双端保留截断（保开头推理起点 + 尾部结论）。
//
// 只保留启发式：LLM 摘要路径已移除——压缩结果是原文的纯函数，同一文本恒定
// （天然 byte-stable，KV cache 前缀不会因摘要异步升级而翻转）。
// 落库与前端显示始终是原文，压缩只作用于发送侧。
//
// 压缩结果按内容 hash 缓存在进程内（重启后重新启发式压缩，确定性一致）。

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

const (
	// reasoningCompressTriggerRunes 触发压缩的最小思考长度（字数）。
	reasoningCompressTriggerRunes = 500
	// reasoningCompressTargetRunes 启发式压缩的目标长度上限（字数）。
	reasoningCompressTargetRunes = 2000
	// reasoningFenceMinStrippedLines 代码块正文超过该行数才删除（≤10 行的短
	// 代码块原样保留）。
	reasoningFenceMinStrippedLines = 10
	// reasoningCodeBlockPlaceholder 被删除代码块的占位标记。
	reasoningCodeBlockPlaceholder = "[代码块已省略]"
)

// reasoningCompressCache 进程内压缩结果缓存：启发式压缩是原文的纯函数，
// 同一文本的压缩结果恒定，缓存只是一次性算好的 memo（重启后重算也一致）。
type reasoningCompressCache struct {
	mu      sync.Mutex
	entries map[string]string
}

var reasoningCompCache = &reasoningCompressCache{
	entries: map[string]string{},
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

// putHeuristic 写入启发式压缩结果（首写生效，保证同 key 恒定）。
func (c *reasoningCompressCache) putHeuristic(key, text string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.entries[key]; !ok {
		c.entries[key] = text
	}
}

// compressReasoningForReplay 发送侧入口：对单条思考文本做启发式压缩。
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

