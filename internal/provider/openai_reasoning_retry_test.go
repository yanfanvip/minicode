package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// ── 错误识别：非法档位 5xx / reasoning_content 字段被拒 ──────────────────────

// TestMatchReasoningParamErrorForStatus llama.cpp/Qwen4 模板校验非法档位时返回
// 500，错误体没有标准 error.param；此前的降级链只在 400 分支触发，500 直接把
// 错误抛给用户。放宽后的识别必须命中该错误体，同时不误判普通 5xx。
func TestMatchReasoningParamErrorForStatus(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   string
		ok     bool
	}{
		{
			name:   "Qwen4 模板拒绝 medium（500）",
			status: http.StatusInternalServerError,
			body:   `{"error":{"message":"Failed to apply chat template: reasoning_effort 'medium' is not supported by this model"}}`,
			want:   "reasoning_effort",
			ok:     true,
		},
		{
			name:   "标准 unknown_parameter（400）",
			status: http.StatusBadRequest,
			body:   `{"error":{"message":"Unknown parameter: 'reasoning_effort'","param":"reasoning_effort"}}`,
			want:   "reasoning_effort",
			ok:     true,
		},
		{
			name:   "reasoning 对象被拒（400）",
			status: http.StatusBadRequest,
			body:   `{"error":{"message":"Unrecognized request argument supplied: reasoning"}}`,
			want:   "reasoning",
			ok:     true,
		},
		{
			name:   "普通 500 不误判",
			status: http.StatusInternalServerError,
			body:   `{"error":{"message":"Internal Server Error"}}`,
			ok:     false,
		},
		{
			name:   "与思考无关的模板报错（400）",
			status: http.StatusBadRequest,
			body:   `{"error":{"message":"Failed to apply chat template: no user message"}}`,
			ok:     false,
		},
	}
	for _, c := range cases {
		got, ok := matchReasoningParamErrorForStatus(c.status, []byte(c.body))
		if ok != c.ok {
			t.Fatalf("%s: ok = %v, want %v (param %q)", c.name, ok, c.ok, got)
		}
		if ok && got != c.want {
			t.Fatalf("%s: param = %q, want %q", c.name, got, c.want)
		}
	}
}

// TestMatchReasoningContentFieldError 严格端点不认 message 级 reasoning_content
// 时会报未知字段；命中后 provider 必须回撤回传，否则每个请求都先撞一次错。
func TestMatchReasoningContentFieldError(t *testing.T) {
	yes := []string{
		`{"error":{"message":"Unrecognized request argument supplied: reasoning_content"}}`,
		`{"error":{"message":"Invalid request: extra inputs are not permitted (reasoning_content)"}}`,
		`{"detail":[{"loc":["body","messages",0,"reasoning_content"],"msg":"Extra inputs are not permitted"}]}`,
	}
	for _, body := range yes {
		if !matchReasoningContentFieldError([]byte(body)) {
			t.Fatalf("should match: %s", body)
		}
	}
	no := []string{
		`{"error":{"message":"Internal Server Error"}}`,
		`{"error":{"message":"The ` + "`reasoning_content`" + ` in the thinking mode must be passed back to the API"}}`,
		`{"error":{"message":"invalid api key"}}`,
	}
	for _, body := range no {
		if matchReasoningContentFieldError([]byte(body)) {
			t.Fatalf("should not match: %s", body)
		}
	}
}

// ── 请求级降级：500 也要收敛 ─────────────────────────────────────────────────

// recordingServer 记录收到的请求体，按预设序列返回错误/成功。
type recordingServer struct {
	mu       sync.Mutex
	requests []map[string]any
	// responses 依次返回：(状态码, 响应体, 是否 SSE 成功响应)
	statuses []int
	bodies   []string
	call     int
}

func (s *recordingServer) handler(t *testing.T) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var parsed map[string]any
		_ = json.Unmarshal(raw, &parsed)
		s.mu.Lock()
		s.requests = append(s.requests, parsed)
		idx := s.call
		s.call++
		s.mu.Unlock()

		status := http.StatusOK
		body := "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ok\"}}]}\ndata: [DONE]\n"
		if idx < len(s.statuses) {
			status = s.statuses[idx]
		}
		if idx < len(s.bodies) {
			body = s.bodies[idx]
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
}

func drain(ch <-chan StreamEvent) {
	for range ch {
	}
}

// TestStreamChatRetriesReasoningParamOn500 回归：端点用 500 拒绝非法档位
// （llama.cpp/Qwen4 模板 `reasoning_effort` 只认 xhigh/high/low/off）时，也要沿
// 降级链收敛——把思考参数整体剥离后重发，而不是把 500 直接抛给用户。
func TestStreamChatRetriesReasoningParamOn500(t *testing.T) {
	srv := &recordingServer{
		statuses: []int{http.StatusInternalServerError},
		bodies: []string{
			`{"error":{"message":"Failed to apply chat template: reasoning_effort 'medium' is not supported by this model"}}`,
		},
	}
	ts := httptest.NewServer(srv.handler(t))
	defer ts.Close()

	p := NewCompatibleProvider("custom/qwen4", "", ts.URL, WireOpenAICompat)
	ch, err := p.StreamChat(context.Background(), StreamRequest{
		Model:         "qwen4",
		Messages:      []ModelMessage{{Role: "user", Content: json.RawMessage(`"hi"`)}},
		ReasoningMode: "medium",
	})
	if err != nil {
		t.Fatalf("StreamChat should recover from a rejected effort level, got error: %v", err)
	}
	drain(ch)

	if len(srv.requests) != 2 {
		t.Fatalf("expect 2 requests (1 rejected + 1 downgraded), got %d", len(srv.requests))
	}
	first := srv.requests[0]
	if _, ok := first["reasoning"]; !ok {
		t.Fatalf("first request must carry the reasoning params: %v", first)
	}
	second := srv.requests[1]
	for _, key := range []string{"reasoning", "reasoning_effort", "reasoning_budget_tokens", "chat_template_kwargs"} {
		if _, ok := second[key]; ok {
			t.Fatalf("downgraded request must omit %q: %v", key, second)
		}
	}
	// 降级级别记住在 provider 上：后续请求不再发被拒的参数。
	if got := p.reasoningFallback.Load(); got != 2 {
		t.Fatalf("reasoningFallback = %d, want 2", got)
	}
}

// TestStreamChatStripsReasoningContentWhenRejected 回归：严格端点（passthrough
// 网关）不认 message 级 reasoning_content，provider 应剥掉该字段并停止回传后
// 重发，而不是每个请求都撞一次 400。
func TestStreamChatStripsReasoningContentWhenRejected(t *testing.T) {
	srv := &recordingServer{
		statuses: []int{http.StatusBadRequest},
		bodies: []string{
			`{"error":{"message":"Unrecognized request argument supplied: reasoning_content"}}`,
		},
	}
	ts := httptest.NewServer(srv.handler(t))
	defer ts.Close()

	p := NewCompatibleProvider("custom/strict", "", ts.URL, WireOpenAICompat)
	thinking := "历史思考"
	ch, err := p.StreamChat(context.Background(), StreamRequest{
		Model: "strict-model",
		Messages: []ModelMessage{
			{Role: "user", Content: json.RawMessage(`"hi"`)},
			{Role: "assistant", Content: json.RawMessage(`"答案"`), Reasoning: thinking},
		},
	})
	if err != nil {
		t.Fatalf("StreamChat should recover from a rejected reasoning_content field: %v", err)
	}
	drain(ch)

	if len(srv.requests) != 2 {
		t.Fatalf("expect 2 requests (1 rejected + 1 stripped), got %d", len(srv.requests))
	}
	if !hasReasoningContentField(t, srv.requests[0]) {
		t.Fatalf("first request should carry reasoning_content: %v", srv.requests[0])
	}
	if hasReasoningContentField(t, srv.requests[1]) {
		t.Fatalf("retry must not carry reasoning_content: %v", srv.requests[1])
	}
	if !p.reasoningContentSuppressed.Load() {
		t.Fatal("provider must remember that the endpoint rejects reasoning_content")
	}

	// 后续请求直接不再回传（不必再撞一次 400）。
	srv.mu.Lock()
	srv.requests = nil
	srv.call = 0
	srv.statuses = nil
	srv.bodies = nil
	srv.mu.Unlock()
	ch, err = p.StreamChat(context.Background(), StreamRequest{
		Model: "strict-model",
		Messages: []ModelMessage{
			{Role: "user", Content: json.RawMessage(`"hi2"`)},
			{Role: "assistant", Content: json.RawMessage(`"答案2"`), Reasoning: thinking},
		},
	})
	if err != nil {
		t.Fatalf("second StreamChat: %v", err)
	}
	drain(ch)
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if len(srv.requests) != 1 {
		t.Fatalf("expect 1 request after suppression, got %d", len(srv.requests))
	}
	if hasReasoningContentField(t, srv.requests[0]) {
		t.Fatalf("suppressed provider must not send reasoning_content: %v", srv.requests[0])
	}
}

func hasReasoningContentField(t *testing.T, body map[string]any) bool {
	t.Helper()
	msgs, ok := body["messages"].([]any)
	if !ok {
		return false
	}
	for _, m := range msgs {
		msg, ok := m.(map[string]any)
		if !ok {
			continue
		}
		if _, has := msg["reasoning_content"]; has {
			return true
		}
	}
	return false
}

// TestRetryBackoff 降级重发用 1s 短退避（只是改写法重发），限流仍走长退避。
func TestRetryBackoff(t *testing.T) {
	if got := retryBackoff(1, http.StatusInternalServerError); got.Seconds() != 1 {
		t.Fatalf("5xx payload fix backoff = %v, want 1s", got)
	}
	if got := retryBackoff(2, http.StatusTooManyRequests); got.Seconds() != 10 {
		t.Fatalf("429 backoff = %v, want 10s", got)
	}
	if !strings.Contains(retryBackoff(1, http.StatusOK).String(), "5") {
		t.Fatalf("other statuses keep the long backoff, got %v", retryBackoff(1, http.StatusOK))
	}
}
