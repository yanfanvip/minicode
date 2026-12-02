package provider

import "strings"

// think 标签：DeepSeek R1 系用 think 开/闭标签，部分模型用 thinking 开/闭标签。
// 这里一律用 "<" + "think" + ">" 拼接书写，避免标签字面量在编辑/传输中被误转成
// 其它字符。各标签首字符不同（thinking 的 'i' 与 think 的 '>'），互不重叠。
const (
	thinkTagOpen     = "<" + "think" + ">"     // think 开标签
	thinkTagClose    = "</" + "think" + ">"    // think 闭标签
	thinkTagOpenAlt  = "<" + "thinking" + ">"  // thinking 开标签
	thinkTagCloseAlt = "</" + "thinking" + ">" // thinking 闭标签
)

var (
	thinkOpenTags  = []string{thinkTagOpenAlt, thinkTagOpen}
	thinkCloseTags = []string{thinkTagCloseAlt, thinkTagClose}
)

// thinkSplitter 在 content 文本流里按 think 标签把「思考」与「正文」切开，用于兜底
// 上游 reasoning parser 失败（思考里含代码围栏「```」、空行「\n\n」等触发其误判标签
// 边界）导致 think 块整段残留在 content 字段的情况：
// 标签内文本 -> 思考（EventReasoning），标签外文本 -> 正文（EventTextDelta）。
//
// 标签可能跨 chunk 到达（如 chunk1 末尾「<th」、chunk2 开头「ink>」），故用 pending
// 缓冲「可能是标签前缀的尾部」，待下个 chunk 确认后再定归属，实现流式切分。
// content 不含标签时，Push 原样把文本归入 text、不产生 reasoning，行为完全不变。
type thinkSplitter struct {
	inThink bool
	openTag string // 当前打开的开标签（"" = 未在思考块内），闭标签按对匹配
	pending string // 可能是标签前缀的尾部，等下个 chunk 确认
}

// Push 送入一段 content 增量，返回应归入思考与正文的文本（可同时非空，例如
// 「正文A + think开 + 思考B」-> text="正文A"、reasoning="思考B"）。
func (t *thinkSplitter) Push(content string) (string, string) {
	var rb, tb strings.Builder
	s := t.pending + content
	t.pending = ""
	for len(s) > 0 {
		if t.inThink {
			// 闭标签必须与打开它的开标签配对：<think> 只被 </think> 闭合，
			// <thinking> 只被 </thinking> 闭合。若混用匹配（如用 </thinking>
			// 闭合 <think>），思考中含字面标签或另一变体标签时会被提前闭
			// 合，导致「思考中断、后半段被误归正文」。
			closeTags := []string{pairedCloseTag(t.openTag)}
			pos, n := indexThinkTag(s, closeTags)
			if pos < 0 {
				head, tail := splitThinkTailPrefix(s, closeTags)
				rb.WriteString(head)
				t.pending = tail
				return rb.String(), tb.String()
			}
			rb.WriteString(s[:pos])
			s = s[pos+n:]
			t.inThink = false
			continue
		}
		pos2, n := indexThinkTag(s, thinkOpenTags)
		pos := pos2
		if pos < 0 {
			head, tail := splitThinkTailPrefix(s, thinkOpenTags)
			tb.WriteString(head)
			t.pending = tail
			return rb.String(), tb.String()
		}
		// n 即标签长度：think 开标签 7 字节、thinking 开标签 11 字节，
		// 由此还原实际打开的标签，闭标签按对匹配。
		if n == len(thinkTagOpenAlt) {
			t.openTag = thinkTagOpenAlt
		} else {
			t.openTag = thinkTagOpen
		}
		tb.WriteString(s[:pos])
		s = s[pos+n:]
		t.inThink = true
	}
	return rb.String(), tb.String()
}

// Flush 在流结束时清出缓冲：仍在思考块内则剩余归思考，否则归正文。
func (t *thinkSplitter) Flush() (string, string) {
	if t.inThink {
		r := t.pending
		t.pending = ""
		return r, ""
	}
	x := t.pending
	t.pending = ""
	return "", x
}

// pairedCloseTag 返回与开标签配对的闭标签：<think>→</think>、<thinking>→</thinking>。
// 未知/空开标签兜底 </think>。
func pairedCloseTag(open string) string {
	if open == thinkTagOpenAlt {
		return thinkTagCloseAlt
	}
	return thinkTagClose
}

// indexThinkTag 返回 s 中最早出现的任一标签的位置与该标签长度；无匹配返回 (-1, 0)。
// 同位置多标签时取更长者，避免短标签截断长标签。
func indexThinkTag(s string, tags []string) (int, int) {
	pos, n := -1, 0
	for _, tag := range tags {
		i := strings.Index(s, tag)
		if i < 0 {
			continue
		}
		if pos < 0 || i < pos || (i == pos && len(tag) > n) {
			pos, n = i, len(tag)
		}
	}
	return pos, n
}

// splitThinkTailPrefix 把 s 末尾「可能是某标签真前缀」的最长后缀切为 tail 缓冲，
// 其余为 head。这样被拆到下个 chunk 的标签前缀不会被提前归入正文/思考。
func splitThinkTailPrefix(s string, tags []string) (string, string) {
	maxK := 0
	for _, tag := range tags {
		for k := 1; k < len(tag); k++ {
			if len(s) >= k && strings.HasSuffix(s, tag[:k]) && k > maxK {
				maxK = k
			}
		}
	}
	if maxK == 0 {
		return s, ""
	}
	return s[:len(s)-maxK], s[len(s)-maxK:]
}
