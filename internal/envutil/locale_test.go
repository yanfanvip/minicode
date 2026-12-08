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

func TestPickUTF8Locale(t *testing.T) {
	if got := PickUTF8Locale(); !isUTF8Locale(got) {
		t.Fatalf("PickUTF8Locale() = %q, not a UTF-8 locale", got)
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

func TestEnsureUTF8LocaleSetsFallback(t *testing.T) {
	// fnOS CGI 启动时的典型环境：无 LANG / LC_*，LC_CTYPE=POSIX。
	t.Setenv("LANG", "")
	t.Setenv("LC_CTYPE", "POSIX")
	t.Setenv("LC_ALL", "")

	EnsureUTF8Locale()

	if got := os.Getenv("LC_ALL"); !isUTF8Locale(got) {
		t.Fatalf("LC_ALL = %q, want a UTF-8 locale", got)
	}
}
