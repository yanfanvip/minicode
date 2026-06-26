package server

import (
	"strings"
	"testing"
)

func TestNormalizeListenType(t *testing.T) {
	tests := []struct {
		in   string
		want ListenType
	}{
		{"", ListenTCP},
		{"tcp", ListenTCP},
		{"sockets", ListenSocket},
		{"socket", ListenSocket},
		{"unix", ListenSocket},
		{"SOCKETS", ListenSocket},
	}
	for _, tc := range tests {
		if got := normalizeListenType(tc.in); got != tc.want {
			t.Errorf("normalizeListenType(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestNormalizeWebRoot(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"/app/minicode", "/app/minicode"},
		{"app/minicode", "/app/minicode"},
		{"/app/minicode/", "/app/minicode"},
		{"  /foo/bar/  ", "/foo/bar"},
	}
	for _, tc := range tests {
		if got := normalizeWebRoot(tc.in); got != tc.want {
			t.Errorf("normalizeWebRoot(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestInjectWebRootHTML(t *testing.T) {
	s := &Server{webRoot: "/app/minicode"}
	raw := []byte(`<!DOCTYPE html><html><head><title>MiniCode</title><script src="/assets/index.js"></script><link href="/assets/index.css"></head><body></body></html>`)
	got := string(s.injectWebRootHTML(raw))
	if !strings.Contains(got, `<base href="/app/minicode/">`) {
		t.Fatalf("missing base tag: %q", got)
	}
	if !strings.Contains(got, `window.__MINICODE_WEBROOT__="/app/minicode"`) {
		t.Fatalf("missing webroot script: %q", got)
	}
	if !strings.Contains(got, `src="/app/minicode/assets/index.js"`) {
		t.Fatalf("asset src not rewritten: %q", got)
	}
	if !strings.Contains(got, `href="/app/minicode/assets/index.css"`) {
		t.Fatalf("asset href not rewritten: %q", got)
	}
}

func TestPublicURL(t *testing.T) {
	s := &Server{port: 9595, webRoot: "/app/minicode"}
	if got := s.publicURL(); got != "http://localhost:9595/app/minicode" {
		t.Fatalf("publicURL() = %q", got)
	}
}
