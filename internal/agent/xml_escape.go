package agent

import (
	"log/slog"
	"regexp"
	"strings"
)

// xmlTagRe 只匹配「标签头」："<" 可选 "/" + 标签名（形如 <tool_call、</invoke、
// <fn:x）。限定标签名以字母开头，避免把 "a < b"、"i < 3" 这类比较表达式误判成
// 标签。标签头之后是否闭合（有无 ">"）在 escapeXMLTags 里逐个判定：完整标签与
// 未闭合残片（文本末尾/跨 chunk 的 "<tool_use"）都属于危险外形，都需要破坏。
var xmlTagRe = regexp.MustCompile(`</?[A-Za-z][A-Za-z0-9_.:-]*`)

// dangerousTagNames 是「工具调用形态」标签名集合（小写）。只有这些标签会被
// 上游网关（vLLM、llama.cpp server 等的 XML tool-call parser）误解析成真实
// 工具调用/思考段，需要破坏其标签外形；源码/文档里的普通标签（div、html、
// 泛型 T 等）一律原样保留，保证模型读到的源码与磁盘一致。
var dangerousTagNames = map[string]bool{
	"tool": true, "tool_call": true, "tool_calls": true,
	"toolcall": true, "toolcalls": true,
	"tool_use": true, "tool_uses": true, "tooluse": true, "tooluses": true,
	"function": true, "function_call": true, "function_calls": true,
	"functioncall": true, "functioncalls": true,
	"invoke": true,
	"think":  true, "thinking": true,
}

// dangerousTagName 判断一个标签名（不含 </ 与属性部分）是否属于危险的
// 工具调用形态标签。带冒号前缀的名字（如 antml:function_calls）取最后一段
// 判定；antml: 前缀整体视为危险（Claude Artifacts 函数调用格式）。
func dangerousTagName(name string) bool {
	if name == "" {
		return false
	}
	lower := strings.ToLower(name)
	if strings.HasPrefix(lower, "antml:") {
		return true
	}
	if i := strings.LastIndexByte(lower, ':'); i >= 0 {
		lower = lower[i+1:]
	}
	return dangerousTagNames[lower]
}

// escapeXMLTags 把文本中「工具调用形态」标签（见 dangerousTagNames）的 "<"
// 替换为 "&lt;"，破坏其标签外形，返回转义后文本与转义次数。普通 XML 样标签
// 与其余字符原样保留——工具读取的源码里 div、泛型 T 等标签不再被转义，
// 模型看到的内容与磁盘一致，edit/grep 匹配不受影响。
//
// 曾经的代码块豁免（fenced/行内代码跳过）已随「收窄转义范围」一并移除：
// 现在代码块内外行为一致，上游 parser 的 XML 扫描不看 markdown 语义，
// 代码块里的工具调用样标签同样会被误解析，因此一律转义。
func escapeXMLTags(s string) (string, int) {
	matches := xmlTagRe.FindAllStringIndex(s, -1)
	if len(matches) == 0 {
		return s, 0
	}
	var b strings.Builder
	b.Grow(len(s) + len(matches))
	total := 0
	last := 0
	for _, loc := range matches {
		if loc[0] < last {
			// 落在已消费标签内部的标签头（属性值里的 "<" 等），跳过以保持
			// 与整标签匹配一致的非重叠语义。
			continue
		}
		// 标签头之后遇到 ">" 即完整标签；直到文本末尾都没有 ">" 则为未闭合
		// 残片（文本截断/跨 chunk 拼接可被后续文本补齐成完整标签），同样处理。
		end := loc[1]
		if i := strings.IndexByte(s[end:], '>'); i >= 0 {
			end += i + 1
		}
		b.WriteString(s[last:loc[0]])
		tag := s[loc[0]:end]
		if dangerousTagName(tagNameOf(tag)) {
			b.WriteString(strings.Replace(tag, "<", "&lt;", 1))
			total++
		} else {
			b.WriteString(tag)
		}
		last = end
	}
	b.WriteString(s[last:])
	return b.String(), total
}
// tagNameOf 从标签外形（如 tool_call 闭标签、带属性的 invoke 开标签、
// fn:x 自闭合标签）提取标签名（不含 "<"、可选的 "/" 与属性部分）。
func tagNameOf(tag string) string {
	name := tag[1:] // strip "<"
	if strings.HasPrefix(name, "/") {
		name = name[1:]
	}
	if i := strings.IndexAny(name, " \t\r\n>/"); i >= 0 {
		name = name[:i]
	}
	return name
}

//
// 设计约束（KV cache 安全）：转义是确定性的纯函数 —— 相同输入永远得到相同输出，
// 历史回传时每轮转义结果一致，不会破坏 provider 前缀缓存的字节稳定性。
//
// 背景：部分 OpenAI 兼容网关/推理服务（vLLM、llama.cpp server 的 XML tool-call
// parser 等）会对消息 content 文本做 XML 标签扫描，把工具结果/助手输出里出现的
// 工具调用样标签（tool_call、function_calls、invoke 等）误解析成真实工具调用，
// 导致内容被截断、凭空产生工具调用、或思考段被错误归属。发送侧转义这些危险
// 标签的外形即可规避，而普通标签不影响解析器行为，无需转义（转义反而让模型
// 读到失真源码）。
// escapeHistoryText 对历史回传文本做危险标签转义，并按 Debug 级别记录转义详情，
// 便于排查「XML 标签被上层误解析」类问题。
func escapeHistoryText(role string, s string) string {
	escaped, n := escapeXMLTags(s)
	if n > 0 {
		slog.Debug("escaped tool-call-like tags in history replay",
			"role", role, "count", n, "len", len(s))
	}
	return escaped
}
