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
