package agent

import (
	"strings"
	"testing"
)

// 测试用「<」/「>」拼接构造标签字面量，避免标签外形在写入/传输管道中被误转义，
// 与 provider/think_split.go 的约定一致。
const lt = "<"
const gt = ">"

func openTag(name string) string   { return lt + name + gt }
func closeTag(name string) string  { return lt + "/" + name + gt }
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

// escLt 是转义后的 "<"，用码点转义序列（"\u0026lt;"）书写，避免书写管道对
// 标签外形的误处理（与 lt/gt 拼接约定一致）。
const escLt = "\u0026lt;"

// TestEscapeXMLTags_UnclosedFragment 验证未闭合残片的转义与保留：文本末尾/
// 被截断输出里的 "<"+危险标签名（无 ">"）是跨 chunk 可被后续文本补齐的完整
// 标签头部，必须转义；未闭合的普通标签残片与比较表达式保留，源码不失真。
func TestEscapeXMLTags_UnclosedFragment(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"未闭合危险标签尾部转义",
			"输出截断在 " + lt + "tool_use", "输出截断在 " + escLt + "tool_use"},
		{"未闭合闭标签形态转义",
			"残片 " + lt + "/tool_call", "残片 " + escLt + "/tool_call"},
		{"未闭合 thinking 转义", lt + "thinking", escLt + "thinking"},
		{"未闭合 antml 前缀转义", "x " + lt + "antml:function_calls", "x " + escLt + "antml:function_calls"},
		{"大小写不敏感", lt + "TOOL_CALL", escLt + "TOOL_CALL"},
		// 保留区：普通标签残片、比较表达式、非字母开头。
		{"未闭合普通标签保留", "src: " + lt + "div", "src: " + lt + "div"},
		{"比较表达式保留", "a " + lt + " b and i " + lt + " 3", "a " + lt + " b and i " + lt + " 3"},
		{"非字母开头保留", "arr[i] " + lt + "=len", "arr[i] " + lt + "=len"},
	}
	for _, c := range cases {
		got, n := escapeXMLTags(c.in)
		if got != c.want {
			t.Errorf("%s: escapeXMLTags(%q) = %q, want %q", c.name, c.in, got, c.want)
		}
		if (n > 0) != (got != c.in) {
			t.Errorf("%s: count %d inconsistent for %q", c.name, n, c.in)
		}
	}
}

// TestEscapeXMLTags_SplitChunksCannotReassemble 验证跨 chunk 绕过被阻断：
// 危险标签被拆到两个 chunk（"<tool_use" / " name="x">"）时，各自转义后拼接
// 不再能还原出完整标签外形（"<"+标签名+">"）。
func TestEscapeXMLTags_SplitChunksCannotReassemble(t *testing.T) {
	chunk1 := "prefix " + lt + "tool_use"
	chunk2 := ` name="x">body`
	e1, _ := escapeXMLTags(chunk1)
	e2, _ := escapeXMLTags(chunk2)
	joined := e1 + e2
	if strings.Contains(joined, lt+"tool_use") {
		t.Fatalf("split chunks reassemble into intact tag: %q", joined)
	}
	// 与整段转义一致：无论分段与否，最终都不含完整危险标签外形。
	full, _ := escapeXMLTags(chunk1 + chunk2)
	if strings.Contains(full, lt+"tool_use") {
		t.Fatalf("full text still contains intact tag: %q", full)
	}
}

// TestEscapeXMLTags_CrossLineTag 覆盖跨行属性的完整危险标签（旧正则限定行内
// 会漏过 "<tool_use" 换行 " name=...>" 形态）。
func TestEscapeXMLTags_CrossLineTag(t *testing.T) {
	in := "call: " + lt + "tool_use\n  " + `name="read"` + gt + "x" + lt + "/tool_use" + gt
	want := "call: " + escLt + "tool_use\n  " + `name="read"` + gt + "x" + escLt + "/tool_use" + gt
	got, _ := escapeXMLTags(in)
	if got != want {
		t.Fatalf("cross-line tag = %q, want %q", got, want)
	}
}

// TestEscapeXMLTags_TagInsideAttribute 验证非重叠语义：已消费标签内部（属性值）
// 的 "<"+名字 形态不重复处理，转义次数只按外层标签计。
func TestEscapeXMLTags_TagInsideAttribute(t *testing.T) {
	in := lt + `invoke a="` + lt + `tool"` + gt + "body" + lt + "/invoke" + gt
	want := escLt + `invoke a="` + lt + `tool">body` + escLt + `/invoke` + gt
	got, n := escapeXMLTags(in)
	if got != want {
		t.Fatalf("attr inner tag = %q, want %q", got, want)
	}
	if n != 2 {
		t.Fatalf("count = %d, want 2", n)
	}
}
