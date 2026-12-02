package agent

// 死循环检测：思考内容重复 + 工具重复调用。
//
// 思考死循环（ThinkingLoopDetector）：模型陷入重复思考时会持续产出相同或
// 周期性重复的内容直到耗尽输出 token。每累积 1000 字做一次重复检测，命中即
// 中断任务（错误消息自带「重试」按钮），替代旧的「重试耗尽后报错中断」。
//
// 工具死循环（ToolLoopDetector）：同一工具被反复以相同参数调用（同名同参连续
// 多轮），或整轮全是同一工具且参数不再出现新值（在已有参数里打转），判定为
// 死循环并中断任务。同名但参数持续变化视为正常探索，不判定。

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// ThinkingLoopCheckInterval 是思考内容的重复检查间隔（字数）。
	ThinkingLoopCheckInterval = 1000
	// thinkingLoopMaxPeriod 是周期重复检测的最大片段长度（字）。
	thinkingLoopMaxPeriod = 500
	// thinkingLoopWindow 是周期重复检测只关注的尾部窗口（字）。
	thinkingLoopWindow = 3000
	// thinkingLoopBlockRunes 是大块重复检测的块大小（字）。
	thinkingLoopBlockRunes = 1000

	// MaxIdenticalToolCallStreak 是同名同参工具调用的连续轮数上限，超过即判定死循环。
	MaxIdenticalToolCallStreak = 3
	// MaxStaleArgStreak 是整轮均为同一工具且参数全为旧值（未出现新参数）的
	// 连续轮数上限，超过即判定参数打转死循环。参数持续变化的同名调用不判定。
	MaxStaleArgStreak = 2
)

// ThinkingLoopDetector 累积思考内容并在每满 checkInterval 字时检查一次重复。
type ThinkingLoopDetector struct {
	checkInterval int
	maxKeep       int
	buf           []rune
	sinceCheck    int
}

// NewThinkingLoopDetector 创建思考死循环检测器（每 1000 字检查一次）。
func NewThinkingLoopDetector() *ThinkingLoopDetector {
	return &ThinkingLoopDetector{
		checkInterval: ThinkingLoopCheckInterval,
		// 只保留尾部 32k 字：重复几乎总是连续发生，保留全局历史收益低且耗内存。
		maxKeep: 32_000,
	}
}

// Reset 清空累积内容与检查进度（模型产生实际输出时调用，避免跨步骤误报）。
func (d *ThinkingLoopDetector) Reset() {
	d.buf = d.buf[:0]
	d.sinceCheck = 0
}

// Add 追加一段思考增量。返回 (是否死循环, 原因)。
// 每累积满 checkInterval 字执行一次重复检测。
func (d *ThinkingLoopDetector) Add(chunk string) (bool, string) {
	d.buf = append(d.buf, []rune(chunk)...)
	d.sinceCheck += utf8.RuneCountInString(chunk)
	if len(d.buf) > d.maxKeep {
		d.buf = d.buf[len(d.buf)-d.maxKeep:]
	}
	if d.sinceCheck < d.checkInterval {
		return false, ""
	}
	d.sinceCheck = 0
	return ThinkingLoopCheck(string(d.buf))
}

// ThinkingLoopCheck 检查文本是否陷入死循环（内容重复），返回 (是否死循环, 原因)。
//
// 两种模式：
//  1. 周期重复：尾部由同一短片段连续重复构成（如「读取文件读取文件读取文件…」）。
//     短片段（<20 字）要求连续重复 ≥5 次，长片段（≥20 字）要求 ≥3 次，避免
//     语气词/数字串连发造成的误报。
//  2. 大块重复：最近 1000 字的内容在前文中完整出现过（整段循环）。
//
// 比较前折叠全部空白，避免换行/缩进差异掩盖重复。
func ThinkingLoopCheck(text string) (bool, string) {
	norm := []rune(normalizeThinking(text))
	if seg, ok := detectPeriodicRepeat(norm); ok {
		return true, fmt.Sprintf("思考内容以「%s…」循环重复", segPreview(seg))
	}
	if seg, ok := detectBlockRepeat(norm); ok {
		return true, fmt.Sprintf("思考内容整段重复「%s…」", segPreview(seg))
	}
	return false, ""
}

// detectPeriodicRepeat 检测尾部的周期性重复片段（输入需已归一化）。
func detectPeriodicRepeat(norm []rune) (string, bool) {
	n := len(norm)
	start := 0
	if n > thinkingLoopWindow {
		start = n - thinkingLoopWindow
	}
	limit := (n - start) / 3
	if limit > thinkingLoopMaxPeriod {
		limit = thinkingLoopMaxPeriod
	}
	for p := 3; p <= limit; p++ {
		seg := string(norm[n-p : n])
		// 要求片段含字母（数字/标点连发不算循环），排除「0x00000000」这类误报。
		if !hasLetterRune(seg) {
			continue
		}
		minRepeats := 3
		if p < 20 {
			minRepeats = 5
		}
		if n-start < p*minRepeats {
			continue
		}
		repeats := 1
		for i := n - 2*p; i >= start; i -= p {
			if string(norm[i:i+p]) != seg {
				break
			}
			repeats++
		}
		if repeats >= minRepeats {
			return seg, true
		}
	}
	return "", false
}

// detectBlockRepeat 检测最近 1000 字大块是否在前文中出现过（输入需已归一化）。
func detectBlockRepeat(norm []rune) (string, bool) {
	n := len(norm)
	if n < thinkingLoopBlockRunes*2 {
		return "", false
	}
	seg := string(norm[n-thinkingLoopBlockRunes : n])
	if seg == "" || !hasLetterRune(seg) {
		return "", false
	}
	prev := string(norm[:n-thinkingLoopBlockRunes])
	if strings.Contains(prev, seg) {
		return seg, true
	}
	return "", false
}

// normalizeThinking 折叠所有空白，使重复比较不受换行/缩进差异影响。
func normalizeThinking(s string) string {
	return strings.Join(strings.Fields(s), "")
}

// hasLetterRune 报告片段是否包含至少一个字母（含 CJK），
// 排除纯数字/标点连发（如「。。。。」「000000」）被误判为循环。
func hasLetterRune(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

// segPreview 截取片段预览用于错误消息展示。
func segPreview(s string) string {
	const max = 30
	runes := []rune(s)
	if len(runes) > max {
		return string(runes[:max])
	}
	return s
}

// ToolLoopDetector 跟踪跨轮工具调用指纹，检测重复调用同一工具的死循环。
// 每轮工具调用执行后调用 Observe；未在本轮出现的指纹自动清零（连续语义）。
type ToolLoopDetector struct {
	fpStreak    map[string]int  // 同名同参指纹 → 连续出现轮数
	name        string          // 当前「整轮同名」的工具名
	seenArgs    map[string]bool // 当前同名连续期间出现过的参数指纹
	staleStreak int             // 整轮参数全为旧值（未出现新参数）的连续轮数
}

// NewToolLoopDetector 创建工具死循环检测器。
func NewToolLoopDetector() *ToolLoopDetector {
	return &ToolLoopDetector{fpStreak: make(map[string]int)}
}

// Reset 清空所有跟踪状态（模型输出纯文本的自然断点时调用）。
func (d *ToolLoopDetector) Reset() {
	d.fpStreak = make(map[string]int)
	d.name = ""
	d.seenArgs = nil
	d.staleStreak = 0
}

// Observe 记录一轮工具调用（同一步内确定要执行的调用集合，在执行前调用，
// 以便死循环时跳过执行）。返回 (是否死循环, 原因)。
func (d *ToolLoopDetector) Observe(calls []pendingToolCall) (bool, string) {
	if len(calls) == 0 {
		d.Reset()
		return false, ""
	}
	next := make(map[string]int, len(calls))
	name := ""
	nameSet := false // 不能用 name=="" 做哨兵：上游误解析可产生空名工具调用（真实值恰为空串）
	sameName := true
	for _, tc := range calls {
		fp := tc.Name + ":" + strings.TrimSpace(string(tc.Input))
		next[fp] = d.fpStreak[fp] + 1
		if next[fp] >= MaxIdenticalToolCallStreak {
			return true, fmt.Sprintf("工具 %s 以相同参数连续调用 %d 轮", tc.Name, next[fp])
		}
		if !nameSet {
			name, nameSet = tc.Name, true
		} else if name != tc.Name {
			sameName = false
		}
	}
	d.fpStreak = next
	if !sameName {
		// 混合工具轮：退出同名语境，参数打转跟踪重新开始。
		d.name, d.seenArgs, d.staleStreak = "", nil, 0
		return false, ""
	}
	// seenArgs 为 nil 时必须重建：混合轮/Reset 会把它清成 nil，而空名工具
	// （name 恰为 ""，与零值 d.name 相等）不会触发下面的换名重建分支，
	// 此前直接 seenArgs[fp]=true 会向 nil map 赋值 panic（会话异常中断）。
	if name != d.name || d.seenArgs == nil {
		d.name, d.seenArgs, d.staleStreak = name, make(map[string]bool, len(next)), 0
	}
	stale := true
	for fp := range next {
		if !d.seenArgs[fp] {
			stale = false
		}
		d.seenArgs[fp] = true
	}
	if stale {
		d.staleStreak++
		if d.staleStreak >= MaxStaleArgStreak {
			return true, fmt.Sprintf("工具 %s 参数不再变化，连续 %d 轮调用的均为已出现过的参数", name, d.staleStreak)
		}
	} else {
		d.staleStreak = 0
	}
	return false, ""
}
