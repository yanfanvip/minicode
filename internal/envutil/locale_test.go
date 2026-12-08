package envutil

import (
	"os"
	"testing"
)

func TestIsUTF8Locale(t *testing.T) {
	cases := map[string]bool{
		"":              false,
		"C":             false,
		"POSIX":         false,
		"zh_CN.UTF-8":   true,
		"zh_CN.utf8":    true,
		"en_US.UTF-8":   true,
		"en_US.utf8":    true,
		"C.UTF-8":       true,
		"C.utf8":        true,
		"en_US.ISO8859": false,
	}
	for in, want := range cases {
		if got := isUTF8Locale(in); got != want {
			t.Errorf("isUTF8Locale(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestPickUTF8LocaleFrom(t *testing.T) {
	cases := []struct {
		name      string
		available []string
		want      string
	}{
		{"prefers C.UTF-8", []string{"C", "C.UTF-8", "en_US.UTF-8"}, "C.UTF-8"},
		{"falls back to en_US", []string{"C", "en_US.utf8"}, "en_US.UTF-8"},
		{"falls back to zh_CN", []string{"POSIX", "zh_CN.utf8"}, "zh_CN.UTF-8"},
		{"none available", []string{"C", "POSIX"}, ""},
		{"dash spelling normalized", []string{"c.utf8"}, "C.UTF-8"},
	}
	for _, tc := range cases {
		if got := pickUTF8LocaleFrom(tc.available); got != tc.want {
			t.Errorf("%s: pickUTF8LocaleFrom(%v) = %q, want %q", tc.name, tc.available, got, tc.want)
		}
	}
}

func TestPickUTF8LocaleIsValidOrEmpty(t *testing.T) {
	// 真实系统上可能没有安装任何 UTF-8 locale；此时应返回空串表示不兜底，
	// 绝不能返回一个不存在的 locale 名。
	if got := PickUTF8Locale(); got != "" && !isUTF8Locale(got) {
		t.Fatalf("PickUTF8Locale() = %q, not a UTF-8 locale", got)
	}
}

func TestHasUTF8LocaleRespectsPriority(t *testing.T) {
	cases := []struct {
		name                 string
		lcAll, lcCtype, lang string
		want                 bool
	}{
		{"LC_ALL wins over LANG", "C", "", "zh_CN.UTF-8", false},
		{"LC_ALL POSIX blocks LANG", "POSIX", "en_US.UTF-8", "zh_CN.UTF-8", false},
		{"LC_CTYPE wins over LANG", "", "C", "zh_CN.UTF-8", false},
		{"LC_ALL UTF-8", "C.UTF-8", "C", "C", true},
		{"LC_CTYPE UTF-8", "", "en_US.UTF-8", "C", true},
		{"only LANG UTF-8", "", "", "zh_CN.UTF-8", true},
		{"nothing set", "", "", "", false},
		{"all non-UTF-8", "C", "C", "POSIX", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("LC_ALL", tc.lcAll)
			t.Setenv("LC_CTYPE", tc.lcCtype)
			t.Setenv("LANG", tc.lang)
			if got := hasUTF8Locale(); got != tc.want {
				t.Fatalf("hasUTF8Locale() = %v, want %v (LC_ALL=%q LC_CTYPE=%q LANG=%q)",
					got, tc.want, tc.lcAll, tc.lcCtype, tc.lang)
			}
		})
	}
}

func TestEnsureUTF8LocaleKeepsExisting(t *testing.T) {
	t.Setenv("LANG", "en_US.UTF-8")
	t.Setenv("LC_CTYPE", "")
	t.Setenv("LC_ALL", "")

	EnsureUTF8Locale()

	if got := os.Getenv("LC_ALL"); got != "" {
		t.Fatalf("LC_ALL = %q, should stay empty when LANG is UTF-8", got)
	}
}

func TestEnsureUTF8LocaleOverridesNonUTF8LCAll(t *testing.T) {
	// LC_ALL=C 会遮蔽 LANG 的 UTF-8 设置，必须被兜底覆盖。
	t.Setenv("LANG", "zh_CN.UTF-8")
	t.Setenv("LC_CTYPE", "")
	t.Setenv("LC_ALL", "C")

	EnsureUTF8Locale()

	got := os.Getenv("LC_ALL")
	if got == "C" {
		t.Fatalf("LC_ALL still C; active locale was never UTF-8")
	}
	if got != "" && !isUTF8Locale(got) {
		t.Fatalf("LC_ALL = %q, want UTF-8 or empty (when no UTF-8 locale is installed)", got)
	}
}

func TestEnsureUTF8LocaleSetsFallback(t *testing.T) {
	// fnOS CGI 启动时的典型环境：无 LANG / LC_*，LC_CTYPE=POSIX。
	t.Setenv("LANG", "")
	t.Setenv("LC_CTYPE", "POSIX")
	t.Setenv("LC_ALL", "")

	EnsureUTF8Locale()

	got := os.Getenv("LC_ALL")
	if got == "POSIX" {
		t.Fatalf("LC_ALL = POSIX, expected fallback to change the active locale")
	}
	if got != "" && !isUTF8Locale(got) {
		t.Fatalf("LC_ALL = %q, want a UTF-8 locale", got)
	}
}
