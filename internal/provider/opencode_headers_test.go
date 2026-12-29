package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestSetOpenCodeHeaders_SessionFromRequest：Go 端点强制 x-opencode-session，
// 值取 StreamRequest.SessionID（同一会话稳定，供 Console 路由与 prompt 缓存），
// 同时上报自定义 User-Agent。
func TestSetOpenCodeHeaders_SessionFromRequest(t *testing.T) {
	p := NewCompatibleProvider("custom/opencodego", "oc_sk_x", "https://opencode.ai/inference/go/openai/v1", "opencodego")
	h := http.Header{}
	p.setOpenCodeHeaders(h, StreamRequest{SessionID: "ses_abc123"})

	if got := h.Get("x-opencode-session"); got != "ses_abc123" {
		t.Fatalf("x-opencode-session = %q, want %q", got, "ses_abc123")
	}
	if got := h.Get("User-Agent"); got != UserAgent {
		t.Fatalf("User-Agent = %q, want %q", got, UserAgent)
	}
}

// TestSetOpenCodeHeaders_FallbackWhenNoSession：摘要/图片描述等辅助请求不带
// SessionID；Go 端点缺 session 直接 400 MissingSessionID，须用稳定兜底值。
func TestSetOpenCodeHeaders_FallbackWhenNoSession(t *testing.T) {
	p := NewCompatibleProvider("custom/opencodego", "", "https://opencode.ai/inference/go/openai/v1", "opencodego")
	h := http.Header{}
	p.setOpenCodeHeaders(h, StreamRequest{})

	if got := h.Get("x-opencode-session"); got != openCodeSessionFallback {
		t.Fatalf("x-opencode-session = %q, want %q", got, openCodeSessionFallback)
	}
}

// TestSetOpenCodeHeaders_SkipsOtherPresets：非 OpenCode preset 不得注入
// x-opencode-session（严格端点会因未知 header 拒绝请求）。
func TestSetOpenCodeHeaders_SkipsOtherPresets(t *testing.T) {
	for _, pt := range []string{WireOpenAICompat, "deepseek", "custom"} {
		p := NewCompatibleProvider("custom/x", "", "http://localhost:1/v1", pt)
		h := http.Header{}
		p.setOpenCodeHeaders(h, StreamRequest{SessionID: "ses_abc"})
		if _, ok := h["X-Opencode-Session"]; ok {
			t.Fatalf("preset %q must not receive x-opencode-session", pt)
		}
		if _, ok := h["User-Agent"]; ok {
			t.Fatalf("preset %q must not receive a custom User-Agent", pt)
		}
	}
}

// TestStreamChatSendsOpenCodeHeaders 接线验证：StreamChat 实际发出的 HTTP
// 请求携带 x-opencode-session 与自定义 User-Agent（覆盖请求构造与重试路径
// 共用的 header 设置点）。
func TestStreamChatSendsOpenCodeHeaders(t *testing.T) {
	var gotSession, gotUA string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSession = r.Header.Get("x-opencode-session")
		gotUA = r.Header.Get("User-Agent")
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\ndata: [DONE]\n\n"))
	}))
	defer ts.Close()

	p := NewCompatibleProvider("custom/opencodego", "oc_sk_x", ts.URL, "opencodego")
	ch, err := p.StreamChat(context.Background(), StreamRequest{
		Model:     "kimi-k3",
		SessionID: "ses_conv42",
		Messages:  []ModelMessage{{Role: "user", Content: json.RawMessage(`"hi"`)}},
	})
	if err != nil {
		t.Fatalf("StreamChat: %v", err)
	}
	for range ch {
	}
	if gotSession != "ses_conv42" {
		t.Fatalf("x-opencode-session = %q, want %q", gotSession, "ses_conv42")
	}
	if gotUA != UserAgent {
		t.Fatalf("User-Agent = %q, want %q", gotUA, UserAgent)
	}
}

// TestSetUserAgent：cli 启动时注入的版本化 UA 覆盖默认值；空值不覆盖。
func TestSetUserAgent(t *testing.T) {
	old := UserAgent
	defer func() { UserAgent = old }()

	SetUserAgent("minicode/3.1.1")
	if UserAgent != "minicode/3.1.1" {
		t.Fatalf("UserAgent = %q, want %q", UserAgent, "minicode/3.1.1")
	}
	SetUserAgent("  ")
	if UserAgent != "minicode/3.1.1" {
		t.Fatalf("empty value must not clobber UserAgent, got %q", UserAgent)
	}
}
