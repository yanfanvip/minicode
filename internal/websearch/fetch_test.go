package websearch

import "testing"

func TestLooksLikeURL(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"https://example.com/page", true},
		{"http://foo.bar/baz?q=1", true},
		{"  https://example.com  ", true},
		{"Go 1.22 release notes", false},
		{"example.com", false},
		{"", false},
	}
	for _, tc := range cases {
		if got := LooksLikeURL(tc.in); got != tc.want {
			t.Fatalf("LooksLikeURL(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestExtractURLFromText(t *testing.T) {
	u, ok := ExtractURLFromText("please read https://go.dev/doc/ for details")
	if !ok || u != "https://go.dev/doc/" {
		t.Fatalf("got %q ok=%v", u, ok)
	}
}

func TestSplitMarkdownTitle(t *testing.T) {
	title, body := splitMarkdownTitle("# Hello\n\nWorld")
	if title != "Hello" || body != "World" {
		t.Fatalf("title=%q body=%q", title, body)
	}
}

func TestTruncateRunes(t *testing.T) {
	text, truncated := truncateRunes("你好世界", 2)
	if !truncated || text != "你好" {
		t.Fatalf("got %q truncated=%v", text, truncated)
	}
}
