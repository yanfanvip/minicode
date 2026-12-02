package agent

import "testing"

func TestEscapeXMLTags_Basic(t *testing.T) {
	cases := []struct{ in, want string }{
		{"hello <world>", "hello &lt;world>"},
		{"a <tool_call>{}</tool_call> b", "a &lt;tool_call>{}&lt;/tool_call> b"},
		{"自闭合 <fn name=\"x\"/> 标签", "自闭合 &lt;fn name=\"x\"/> 标签"},
		{"比较 a < b 和 i < 3 不是标签", "比较 a < b 和 i < 3 不是标签"},
		{"普通文本不变", "普通文本不变"},
	}
	for _, c := range cases {
		got, n := escapeXMLTags(c.in)
		if got != c.want {
			t.Errorf("escapeXMLTags(%q) = %q, want %q", c.in, got, c.want)
		}
		if (n > 0) != (got != c.in) {
			t.Errorf("count %d inconsistent for %q", n, c.in)
		}
	}
}

func TestEscapeXMLTags_Deterministic(t *testing.T) {
	in := "<tool_call><args>x < y</args></tool_call>"
	a, _ := escapeXMLTags(in)
	b, _ := escapeXMLTags(in)
	if a != b {
		t.Fatalf("not deterministic: %q vs %q", a, b)
	}
}

func TestEscapeXMLTags_CodeAware(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"行内代码不转义", "用 `<div>` 标签", "用 `<div>` 标签"},
		{"fenced 块内不转义", "示例：\n```html\n<div class=\"x\">hi</div>\n```\n完毕", "示例：\n```html\n<div class=\"x\">hi</div>\n```\n完毕"},
		{"块外仍转义", "<tool_call>{}</tool_call>", "&lt;tool_call>{}&lt;/tool_call>"},
		{"混合", "代码 `<b>` 与 <fn:x/> 均见", "代码 `<b>` 与 &lt;fn:x/> 均见"},
		{"孤立反引号不吞文本", "it's a ` backtick <tag> tail", "it's a ` backtick &lt;tag> tail"},
	}
	for _, c := range cases {
		got, _ := escapeXMLTagsWithCodeAware(c.in)
		if got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestEscapeXMLTags_CodeAwareDeterministic(t *testing.T) {
	in := "```go\n<tmpl>\n```\n<tag> after `x` <y/>"
	a, _ := escapeXMLTagsWithCodeAware(in)
	b, _ := escapeXMLTagsWithCodeAware(in)
	if a != b {
		t.Fatalf("not deterministic: %q vs %q", a, b)
	}
}
