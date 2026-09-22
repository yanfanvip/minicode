package main

// agent_request_recorder 是 MiniCode OpenAI 兼容 Agent 请求的抓包脚本。
//
// 模式：
//   1. 固定响应（默认）：本地生成与当前程序解析逻辑一致的 SSE，可模拟 MiMo 并行工具调用。
//   2. 上游转发（UPSTREAM_URL）：记录 MiniCode 发来的原始请求和上游完整 SSE，再原样转发。
//
// 日志：
//   logs/requests/<请求ID>.json  —— method、URL、headers、解析后的 body 及结构统计
//   logs/responses/<请求ID>.sse  —— 固定响应或真实上游返回的原始 SSE
//   logs/responses/<请求ID>.json —— 每个 SSE data 块的 JSON 结构和最终汇总
//
// 运行示例：
//   go run ./test/agent_request_recorder.go
//   UPSTREAM_URL=https://api.xiaomimimo.com/v1 go run ./test/agent_request_recorder.go
// 然后在 MiniCode 中将模型 Provider Base URL 配为 http://127.0.0.1:8080/v1。

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

const defaultListen = "127.0.0.1:8080"
const defaultModel = "mimo-v2.6-flash"
const defaultLogDir = "test/logs"

type config struct {
	listen         string
	logDir         string
	upstreamURL    string
	apiKey         string
	model          string
	reasoningMode  string
	toolCallCount  int
	requestTimeout time.Duration
}

type requestRecord struct {
	Timestamp      time.Time           `json:"timestamp"`
	RequestId      string              `json:"requestId"`
	Method         string              `json:"method"`
	URL            string              `json:"url"`
	Headers        map[string][]string `json:"headers"`
	BodyBytes      int                 `json:"bodyBytes"`
	Body           map[string]any      `json:"body"`
	BodyStructure  map[string]any      `json:"bodyStructure"`
	UpstreamURL    string              `json:"upstreamUrl,omitempty"`
	RedactedHeader bool                `json:"redactedHeader"`
}

type responseRecord struct {
	Timestamp     time.Time           `json:"timestamp"`
	RequestId     string              `json:"requestId"`
	Mode          string              `json:"mode"`
	StatusCode    int                 `json:"statusCode"`
	Headers       map[string][]string `json:"headers"`
	SSEChunks     int                 `json:"sseChunks"`
	ToolCallCount int                 `json:"toolCallCount"`
	ToolNames     []string            `json:"toolNames"`
	FinishReason  string              `json:"finishReason,omitempty"`
	Usage         map[string]any      `json:"usage,omitempty"`
	Structure     map[string]any      `json:"structure"`
	Error         string              `json:"error,omitempty"`
}

func main() {
	cfg := loadConfig()

	if err := os.MkdirAll(filepathJoin(cfg.logDir, "requests"), 0o755); err != nil {
		log.Fatalf("创建请求日志目录失败: %v", err)
	}
	if err := os.MkdirAll(filepathJoin(cfg.logDir, "responses"), 0o755); err != nil {
		log.Fatalf("创建响应日志目录失败: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	handler := newRecorderHandler(cfg)
	server := &http.Server{
		Addr:              cfg.listen,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("Agent 请求捕获服务已启动: http://%s/v1", cfg.listen)
		if cfg.upstreamURL == "" {
			log.Printf("模式: 固定响应（%d 个并行工具调用，model=%s）", cfg.toolCallCount, cfg.model)
		} else {
			log.Printf("模式: 转发上游 %s", cfg.upstreamURL)
		}
		log.Printf("日志目录: %s", cfg.logDir)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("HTTP 服务退出: %v", err)
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = server.Shutdown(shutdownCtx)
	log.Printf("Agent 请求捕获服务已停止")
}

func loadConfig() config {
	listen := envOr("LISTEN_ADDR", defaultListen)
	logDir := envOr("LOG_DIR", defaultLogDir)
	model := envOr("MODEL", defaultModel)
	toolCallCount := envInt("TOOL_CALL_COUNT", 3)
	if toolCallCount < 1 {
		toolCallCount = 1
	}
	if toolCallCount > 100 {
		toolCallCount = 100
	}

	return config{
		listen:         listen,
		logDir:         logDir,
		upstreamURL:    strings.TrimRight(strings.TrimSpace(os.Getenv("UPSTREAM_URL")), "/"),
		apiKey:         strings.TrimSpace(os.Getenv("UPSTREAM_API_KEY")),
		model:          model,
		reasoningMode:  strings.TrimSpace(os.Getenv("REASONING_MODE")),
		toolCallCount:  toolCallCount,
		requestTimeout: time.Duration(envInt("REQUEST_TIMEOUT_SECONDS", 600)) * time.Second,
	}
}

func newRecorderHandler(cfg config) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		handleChatCompletion(w, r, cfg)
	})
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	return securityHeaders(mux)
}

func handleChatCompletion(w http.ResponseWriter, r *http.Request, cfg config) {
	if r.Method != http.MethodPost {
		http.Error(w, "仅支持 POST /v1/chat/completions", http.StatusMethodNotAllowed)
		return
	}

	requestBody, err := io.ReadAll(io.LimitReader(r.Body, 64<<20))
	if err != nil {
		http.Error(w, fmt.Sprintf("读取请求失败: %v", err), http.StatusBadRequest)
		return
	}

	var parsedBody map[string]any
	if err := json.Unmarshal(requestBody, &parsedBody); err != nil {
		parsedBody = map[string]any{
			"rawBytes":   len(requestBody),
			"parseError": err.Error(),
			"rawPreview": safePreview(requestBody),
		}
	}

	requestID := fmt.Sprintf("%s-%06d", time.Now().Format("20060102-150405.000000"), time.Now().UnixNano()%1000000)
	headers := redactHeaders(r.Header)
	requestRecord := requestRecord{
		Timestamp:      time.Now(),
		RequestId:      requestID,
		Method:         r.Method,
		URL:            r.URL.String(),
		Headers:        headers,
		BodyBytes:      len(requestBody),
		Body:           parsedBody,
		BodyStructure:  describeJSONStructure(parsedBody),
		UpstreamURL:    cfg.upstreamURL,
		RedactedHeader: true,
	}
	if err := writeJSON(filepathJoin(cfg.logDir, "requests", requestID+".json"), requestRecord); err != nil {
		log.Printf("[%s] 写请求日志失败: %v", requestID, err)
	}

	log.Printf("[%s] 收到请求 %s %s, bytes=%d, tools=%s, messages=%d, upstream=%t",
		requestID, r.Method, r.URL.Path, len(requestBody), describeToolNames(parsedBody), countMessages(parsedBody), cfg.upstreamURL != "")

	if cfg.upstreamURL != "" {
		proxyUpstream(w, r, cfg, requestBody, requestID)
		return
	}

	sse := buildFixedSSE(cfg)
	if err := writeResponseLog(cfg.logDir, requestID, "fixed", 200, sse, parsedBody); err != nil {
		log.Printf("[%s] 写响应日志失败: %v", requestID, err)
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, sse)
}

func proxyUpstream(w http.ResponseWriter, r *http.Request, cfg config, requestBody []byte, requestID string) {
	target, err := url.Parse(cfg.upstreamURL + "/chat/completions")
	if err != nil {
		http.Error(w, fmt.Sprintf("解析上游地址失败: %v", err), http.StatusBadGateway)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), cfg.requestTimeout)
	defer cancel()

	upstreamReq, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), bytes.NewReader(requestBody))
	if err != nil {
		http.Error(w, fmt.Sprintf("创建上游请求失败: %v", err), http.StatusBadGateway)
		return
	}
	copyRequestHeaders(r.Header, upstreamReq.Header)
	if cfg.apiKey != "" {
		upstreamReq.Header.Set("Authorization", bearer(cfg.apiKey))
	}

	client := &http.Client{
		Timeout:       0,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return nil },
	}
	resp, err := client.Do(upstreamReq)
	if err != nil {
		log.Printf("[%s] 上游请求失败: %v", requestID, err)
		http.Error(w, fmt.Sprintf("上游请求失败: %v", err), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		log.Printf("[%s] 读取上游响应失败: %v", requestID, err)
		http.Error(w, fmt.Sprintf("读取上游响应失败: %v", err), http.StatusBadGateway)
		return
	}

	if err := writeResponseLog(cfg.logDir, requestID, "upstream", resp.StatusCode, string(responseBody), parsedRequestBody(requestBody)); err != nil {
		log.Printf("[%s] 写响应日志失败: %v", requestID, err)
	}
	log.Printf("[%s] 上游返回 status=%d, bytes=%d", requestID, resp.StatusCode, len(responseBody))

	copyHeader(w.Header(), resp.Header)
	w.Header().Del("Content-Length")
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(responseBody)
}

func buildFixedSSE(cfg config) string {
	var sb strings.Builder
	responseID := fmt.Sprintf("chatcmpl-minicode-test-%d", time.Now().UnixNano())
	createdAt := time.Now().Unix()

	writeSSE := func(v any) {
		data, _ := json.Marshal(v)
		sb.WriteString("data: ")
		sb.Write(data)
		sb.WriteString("\n\n")
	}

	writeSSE(map[string]any{
		"id":      responseID,
		"object":  "chat.completion.chunk",
		"created": createdAt,
		"model":   cfg.model,
		"choices": []map[string]any{{
			"index": 0,
			"delta": map[string]any{"role": "assistant", "content": ""},
		}},
	})

	for i := 0; i < cfg.toolCallCount; i++ {
		arguments := `{"pattern":"test/**/*","directory":"source"}`
		if i%2 == 1 {
			arguments = `{"pattern":"**/*.go","directory":"source"}`
		}
		writeSSE(map[string]any{
			"id":      responseID,
			"object":  "chat.completion.chunk",
			"created": createdAt,
			"model":   cfg.model,
			"choices": []map[string]any{{
				"index": 0,
				"delta": map[string]any{
					"role": "assistant",
					"tool_calls": []map[string]any{{
						"index": i,
						"id":    fmt.Sprintf("call_minicode_test_%d", i),
						"type":  "function",
						"function": map[string]any{
							"name":      "glob",
							"arguments": arguments,
						},
					}},
				},
			}},
		})
	}

	writeSSE(map[string]any{
		"id":      responseID,
		"object":  "chat.completion.chunk",
		"created": createdAt,
		"model":   cfg.model,
		"choices": []map[string]any{{
			"index":         0,
			"delta":         map[string]any{},
			"finish_reason": "tool_calls",
		}},
		"usage": map[string]any{
			"prompt_tokens":             100,
			"completion_tokens":         20,
			"total_tokens":              120,
			"prompt_tokens_details":     map[string]any{"cached_tokens": 0},
			"completion_tokens_details": map[string]any{"reasoning_tokens": 0},
		},
	})
	sb.WriteString("data: [DONE]\n\n")
	return sb.String()
}

func writeResponseLog(logDir, requestID, mode string, statusCode int, rawBody string, requestBody map[string]any) error {
	chunks, chunkStructures := parseSSE(rawBody)
	summary := summarizeResponse(chunks, requestBody)

	rawPath := filepathJoin(logDir, "responses", requestID+".sse")
	if err := writeRaw(rawPath, []byte(rawBody)); err != nil {
		return err
	}

	record := responseRecord{
		Timestamp:     time.Now(),
		RequestId:     requestID,
		Mode:          mode,
		StatusCode:    statusCode,
		Headers:       map[string][]string{},
		SSEChunks:     len(chunks),
		ToolCallCount: summary.toolCallCount,
		ToolNames:     summary.toolNames,
		FinishReason:  summary.finishReason,
		Usage:         summary.usage,
		Structure: map[string]any{
			"firstChunk":   firstStructure(chunkStructures),
			"allChunkKeys": uniqueKeys(chunkStructures),
		},
		Error: summary.err,
	}
	recordPath := filepathJoin(logDir, "responses", requestID+".json")
	return writeJSON(recordPath, record)
}

type parsedSSEChunk struct {
	Index  int
	Data   string
	Parsed map[string]any
	Error  string
}

type responseSummary struct {
	toolCallCount int
	toolNames     []string
	finishReason  string
	usage         map[string]any
	err           string
}

func parseSSE(raw string) ([]parsedSSEChunk, []map[string]any) {
	var chunks []parsedSSEChunk
	var structures []map[string]any
	for _, line := range strings.Split(raw, "\n") {
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		data := strings.TrimPrefix(line, "data: ")
		if data == "[DONE]" {
			continue
		}
		chunk := parsedSSEChunk{Index: len(chunks), Data: data}
		var value map[string]any
		if err := json.Unmarshal([]byte(data), &value); err != nil {
			chunk.Error = err.Error()
		} else {
			chunk.Parsed = value
			structures = append(structures, describeJSONStructure(value))
		}
		chunks = append(chunks, chunk)
	}
	return chunks, structures
}

func summarizeResponse(chunks []parsedSSEChunk, requestBody map[string]any) responseSummary {
	summary := responseSummary{toolNames: []string{}}
	seenNames := map[string]bool{}
	for _, chunk := range chunks {
		if chunk.Error != "" && summary.err == "" {
			summary.err = chunk.Error
		}
		if usage, ok := chunk.Parsed["usage"].(map[string]any); ok && usage != nil {
			summary.usage = usage
		}
		choices, ok := chunk.Parsed["choices"].([]any)
		if !ok || len(choices) == 0 {
			continue
		}
		first, ok := choices[0].(map[string]any)
		if !ok {
			continue
		}
		if finish, ok := first["finish_reason"].(string); ok && finish != "" {
			summary.finishReason = finish
		}
		delta, ok := first["delta"].(map[string]any)
		if !ok {
			continue
		}
		toolCalls, ok := delta["tool_calls"].([]any)
		if !ok {
			continue
		}
		for _, rawCall := range toolCalls {
			call, ok := rawCall.(map[string]any)
			if !ok {
				continue
			}
			summary.toolCallCount++
			function, _ := call["function"].(map[string]any)
			name, _ := function["name"].(string)
			if name != "" && !seenNames[name] {
				seenNames[name] = true
				summary.toolNames = append(summary.toolNames, name)
			}
		}
	}
	if summary.finishReason == "" && requestBody != nil {
		summary.finishReason = ""
	}
	return summary
}

func describeJSONStructure(value any) map[string]any {
	result := map[string]any{}
	describeValueInto("", value, result)
	return result
}

func describeValueInto(prefix string, value any, out map[string]any) {
	switch typed := value.(type) {
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		if prefix == "" {
			out["objectKeys"] = keys
		}
		for key, child := range typed {
			childPrefix := strings.TrimSpace(strings.Trim(prefix, ".") + "." + key)
			describeValueInto(childPrefix, child, out)
		}
	case []any:
		if prefix == "" {
			out["arrayLength"] = len(typed)
		}
		if len(typed) > 0 {
			describeValueInto(prefix, typed[0], out)
		}
	default:
		out[prefix] = fmt.Sprintf("%T", value)
	}
}

func firstStructure(structures []map[string]any) map[string]any {
	if len(structures) == 0 {
		return map[string]any{}
	}
	return structures[0]
}

func uniqueKeys(structures []map[string]any) []string {
	seen := map[string]bool{}
	keys := []string{}
	for _, structure := range structures {
		if objectKeys, ok := structure["objectKeys"].([]string); ok {
			for _, key := range objectKeys {
				if !seen[key] {
					seen[key] = true
					keys = append(keys, key)
				}
			}
		}
	}
	return keys
}

func describeToolNames(body map[string]any) string {
	tools, ok := body["tools"].([]any)
	if !ok || len(tools) == 0 {
		return "(无)"
	}
	names := make([]string, 0, len(tools))
	for _, rawTool := range tools {
		tool, ok := rawTool.(map[string]any)
		if !ok {
			continue
		}
		function, _ := tool["function"].(map[string]any)
		name, _ := function["name"].(string)
		if name != "" {
			names = append(names, name)
		}
	}
	if len(names) > 12 {
		return strings.Join(names[:12], ",") + fmt.Sprintf(",...(%d)", len(names))
	}
	return strings.Join(names, ",")
}

func countMessages(body map[string]any) int {
	messages, ok := body["messages"].([]any)
	if !ok {
		return 0
	}
	return len(messages)
}

func redactHeaders(header http.Header) map[string][]string {
	result := map[string][]string{}
	for key, values := range header {
		lower := strings.ToLower(key)
		if lower == "authorization" || lower == "x-api-key" || lower == "api-key" || lower == "proxy-authorization" {
			result[key] = []string{"[REDACTED]"}
			continue
		}
		result[key] = append([]string(nil), values...)
	}
	return result
}

func copyRequestHeaders(source, target http.Header) {
	for key, values := range source {
		if shouldSkipForwardHeader(key) {
			continue
		}
		target[key] = append([]string(nil), values...)
	}
}

func shouldSkipForwardHeader(key string) bool {
	lower := strings.ToLower(key)
	return lower == "host" || lower == "content-length" || lower == "connection" || lower == "transfer-encoding"
}

func copyHeader(target, source http.Header) {
	for key, values := range source {
		if strings.EqualFold(key, "Content-Length") {
			continue
		}
		target[key] = append([]string(nil), values...)
	}
}

func parsedRequestBody(body []byte) map[string]any {
	var value map[string]any
	if err := json.Unmarshal(body, &value); err != nil {
		return map[string]any{}
	}
	return value
}

func writeJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return writeRaw(path, append(data, '\n'))
}

func writeRaw(path string, data []byte) error {
	if err := os.MkdirAll(dirOf(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

func dirOf(path string) string {
	index := strings.LastIndexAny(path, `/\`)
	if index < 0 {
		return "."
	}
	return path[:index]
}

func filepathJoin(elem ...string) string {
	return strings.Join(elem, string(os.PathSeparator))
}

func envOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func envInt(key string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	var value int
	if _, err := fmt.Sscanf(raw, "%d", &value); err != nil || value <= 0 {
		return fallback
	}
	return value
}

func safePreview(body []byte) string {
	const limit = 512
	text := strings.TrimSpace(string(body))
	if len(text) > limit {
		return text[:limit] + "..."
	}
	return text
}

func bearer(token string) string {
	if strings.Contains(token, " ") {
		return token
	}
	return "Bearer " + token
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}
