package server

import "testing"

func TestSanitizePlanTitle(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"复古机械时钟", "复古机械时钟"},
		{"## 复古机械时钟\n\n正文", "复古机械时钟"},
		{"标题：实现用户登录", "实现用户登录"},
		{"\"REST API 规划\"", "REST API 规划"},
		{"Let me think about this request carefully. The user wants a clock.", ""},
		{"我需要先理解用户的需求。然后分析代码库。最后给出方案。", ""},
	}
	for _, tc := range tests {
		got := sanitizePlanTitle(tc.in)
		if got != tc.want {
			t.Fatalf("sanitizePlanTitle(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestExcerptTitle_CJK(t *testing.T) {
	got := excerptTitle("帮我实现一个复古风格的机械时钟网页", 7)
	if got != "帮我实现一个复古风格的机械时钟网页" {
		// 24 rune cap
		if len([]rune(got)) > 24 {
			t.Fatalf("expected rune cap, got %q (%d runes)", got, len([]rune(got)))
		}
	}
	long := "帮我实现一个复古风格的机械时钟网页展示系统并支持深色模式"
	got = excerptTitle(long, 7)
	if len([]rune(got)) > 24 {
		t.Fatalf("expected <=24 runes, got %q", got)
	}
}

func TestExcerptTitle_English(t *testing.T) {
	got := excerptTitle("Build a REST API for user authentication with JWT", 7)
	want := "Build a REST API for user authentication"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestLooksLikeReasoningDump(t *testing.T) {
	if !looksLikeReasoningDump("Let me analyze the user's request step by step to produce a good title for this planning session.") {
		t.Fatal("expected reasoning dump")
	}
	if looksLikeReasoningDump("复古机械时钟") {
		t.Fatal("expected valid title")
	}
}
