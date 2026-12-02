package agent

import "testing"

// 测试用「<」/「>」拼接构造标签字面量，避免标签外形在写入/传输管道中被误转义，
// 与 provider/think_split.go 的约定一致。
const lt = "<"
const gt = ">"

func openTag(name string) string  { return lt + name + gt }
func closeTag(name string) string { return lt + "/" + name + gt }
func selfClose(name string) string { return lt + name + "/" + gt }

func TestEscapeXMLTags_Basic(t *testing.T) {
	cases := []struct{ in, want string }{
		// 普通标签原样保留：源码/文档内容不失真。
		{"hello " + openTag("world"), "hello " + openTag("world")},
		{"用 " + openTag("div") + closeTag("div") + " 标签", "用 " + openTag("div") + closeTag("div") + " 标签"},
		{"泛型 " + openTag("T") + " 不动", "泛型 " + openTag("T") + " 不动"},
		{"比较 a < b 和 i < 3 不是标签", "比较 a < b 和 i < 3 不是标签"},
		{"普通文本不变", "普通文本不变"},
		// 工具调用形态标签转义：破坏外形防上游 XML tool-call parser 误解析。
		{"a " + openTag("tool_call") + "{}" + closeTag("tool_call") + " b",
			"a &lt;tool_call>{}&lt;/tool_call> b"},
		{openTag("thinking") + " 思考", "&lt;thinking> 思考"},
		{lt + "invoke name=" + `"x"` + gt + "体" + closeTag("invoke"),
			"&lt;invoke name=" + `"x"` + ">体&lt;/invoke>"},
		{lt + "antml:function_calls" + gt + "体" + closeTag("antml:function_calls"),
			"&lt;antml:function_calls>体&lt;/antml:function_calls>"},
		{selfClose("tool"), "&lt;tool/>"},
		// 大小写不敏感。
		{openTag("TOOL_CALL"), "&lt;TOOL_CALL>"},
		// fn:x 自闭合形态（fn 不在危险清单，原样）。
		{"自闭合 " + lt + "fn:x/" + gt + " 标签", "自闭合 " + lt + "fn:x/" + gt + " 标签"},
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
	in := openTag("tool_call") + openTag("args") + "x < y" + closeTag("args") + closeTag("tool_call")
	a, _ := escapeXMLTags(in)
	b, _ := escapeXMLTags(in)
	if a != b {
		t.Fatalf("not deterministic: %q vs %q", a, b)
	}
}

// TestEscapeXMLTags_NoCodeAwareness 验证收窄转义后代码块豁免已移除：
// 代码块内外行为一致——危险标签一律转义（上游 parser 不看 markdown 语义），
// 普通标签一律保留（源码内容不失真）。
func TestEscapeXMLTags_NoCodeAwareness(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"fenced 内危险标签仍转义",
			"示例：\n```xml\n" + openTag("tool_call") + "\n```\n完毕",
			"示例：\n```xml\n&lt;tool_call>\n```\n完毕"},
		{"行内代码内危险标签仍转义",
			"用 `" + openTag("thinking") + "` 标签",
			"用 `&lt;thinking>` 标签"},
		{"fenced 内普通标签不转义",
			"示例：\n```html\n" + lt + `div class="x"` + gt + "hi" + closeTag("div") + "\n```\n完毕",
			"示例：\n```html\n" + lt + `div class="x"` + gt + "hi" + closeTag("div") + "\n```\n完毕"},
		{"孤立反引号不影响判定",
			"it's a ` backtick " + openTag("tag") + " tail",
			"it's a ` backtick " + openTag("tag") + " tail"},
	}
	for _, c := range cases {
		got, _ := escapeXMLTags(c.in)
		if got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestEscapeXMLTags_CodeAwareDeterministic(t *testing.T) {
	in := "```go\n" + openTag("tmpl") + "\n```\n" + openTag("tag") + " after `x` " + selfClose("y")
	a, _ := escapeXMLTags(in)
	b, _ := escapeXMLTags(in)
	if a != b {
		t.Fatalf("not deterministic: %q vs %q", a, b)
	}
}

func TestTagNameOf(t *testing.T) {
	cases := []struct{ tag, want string }{
		{openTag("tool_call"), "tool_call"},
		{closeTag("think"), "think"},
		{lt + "invoke name=" + `"x"` + gt, "invoke"},
		{selfClose("fn:x"), "fn:x"},
		{lt + "antml:function_calls" + gt, "antml:function_calls"},
	}
	for _, c := range cases {
		if got := tagNameOf(c.tag); got != c.want {
			t.Errorf("tagNameOf(%q) = %q, want %q", c.tag, got, c.want)
		}
	}
}
