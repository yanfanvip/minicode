package agent

import (
	"log/slog"
	"regexp"
	"strings"
)

// xmlTagRe 匹配「XML 样标签」：开/闭/自闭合标签，形如 <tool_call>、</think>、<fn:x a="1"/>。
// 限定标签名以字母开头，避免把 "a < b"、"i < 3" 这类比较表达式误判成标签。
var xmlTagRe = regexp.MustCompile(`</?[A-Za-z][A-Za-z0-9_.:-]*(?:[^>\n]*)?>`)

// inlineCodeRe 匹配行内代码 `` `...` ``：内容不含反引号与换行、长度受限，
// 防止未配对的孤立反引号把后续大段文本误当行内代码吞掉。
var inlineCodeRe = regexp.MustCompile("`[^`\n]{0,500}`")

// fenceLineRe 匹配行首（允许缩进）的 ``` 围栏行（可带语言标记）。
var fenceLineRe = regexp.MustCompile(`(?m)^[ \t]*` + "```")

// escapeXMLTagsWithCodeAware 是 escapeXMLTags 的代码块感知版本：跳过
// markdown fenced 代码块与行内代码里的内容（其中的 XML 样标签是代码示例的
// 一部分，转义会让模型回显出 &lt;tag> 形式的错误代码）。
//
// 仍是确定性纯函数：fenced 状态按行首 ``` 切换、行内代码按配对反引号切分，
// 相同输入永远得到相同输出，不破坏 KV cache 前缀稳定。
func escapeXMLTagsWithCodeAware(s string) (string, int) {
	total := 0
	var out strings.Builder
	out.Grow(len(s))

	fenced := false
	for len(s) > 0 {
		nl := strings.IndexByte(s, '\n')
		var line string
		if nl < 0 {
			line, s = s, ""
		} else {
			line, s = s[:nl+1], s[nl+1:]
		}
		if fenceLineRe.MatchString(strings.TrimRight(line, "\r\n")) {
			// 围栏行原样输出并翻转状态；围栏行本身不会匹配标签，无需转义。
			fenced = !fenced
			out.WriteString(line)
			continue
		}
		if fenced {
			out.WriteString(line)
			continue
		}
		// 非围栏行：先按行内代码切分，代码段原样保留，其余片段做标签转义。
		last := 0
		for _, loc := range inlineCodeRe.FindAllStringIndex(line, -1) {
			escaped, n := escapeXMLTags(line[last:loc[0]])
			total += n
			out.WriteString(escaped)
			out.WriteString(line[loc[0]:loc[1]])
			last = loc[1]
		}
		escaped, n := escapeXMLTags(line[last:])
		total += n
		out.WriteString(escaped)
	}
	return out.String(), total
}
//
// 设计约束（KV cache 安全）：转义是确定性的纯函数 —— 相同输入永远得到相同输出，
// 历史回传时每轮转义结果一致，不会破坏 provider 前缀缓存的字节稳定性。
//
// 背景：部分 OpenAI 兼容网关/推理服务（vLLM、llama.cpp server 的 XML tool-call
// parser 等）会对消息 content 文本做 XML 标签扫描，把工具结果/助手输出里出现的
// <tool_call>、<function_calls> 等样标签误解析成真实工具调用，导致内容被截断、
// 凭空产生工具调用、或思考段被错误归属。发送侧转义标签外形即可规避。
// escapeXMLTags 把文本中所有 XML 样标签的 "<" 替换为 "&lt;"，破坏其标签外形，
// 返回转义后文本与转义次数。其余字符原样保留（代码、正文均不受影响）。
func escapeXMLTags(s string) (string, int) {
	matches := xmlTagRe.FindAllStringIndex(s, -1)
	if len(matches) == 0 {
		return s, 0
	}
	var b strings.Builder
	b.Grow(len(s) + len(matches))
	last := 0
	for _, loc := range matches {
		b.WriteString(s[last:loc[0]])
		tag := s[loc[0]:loc[1]]
		b.WriteString(strings.Replace(tag, "<", "&lt;", 1))
		last = loc[1]
	}
	b.WriteString(s[last:])
	return b.String(), len(matches)
}

// escapeHistoryText 对历史回传文本做标签转义，并按 Debug 级别记录转义详情，
// 便于排查「XML 标签被上层误解析」类问题。
func escapeHistoryText(role string, s string) string {
	escaped, n := escapeXMLTagsWithCodeAware(s)
	if n > 0 {
		slog.Debug("escaped XML-like tags in history replay",
			"role", role, "count", n, "len", len(s))
	}
	return escaped
}
