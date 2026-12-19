package mcp

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
)

// TestCallTool_RespectsContextCancellationWhileQueued guards against a
// regression where acquiring the per-Client call serialization lock used a
// plain sync.Mutex: a call queued behind another in-flight call to the same
// server would ignore its own context cancellation and keep waiting instead
// of returning promptly. Simulates "another call in flight" by pre-filling
// the semaphore, without needing a real MCP server.
func TestCallTool_RespectsContextCancellationWhileQueued(t *testing.T) {
	c := &Client{callSem: newCallSem()}
	c.callSem <- struct{}{} // simulate a call already in flight

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	done := make(chan error, 1)
	go func() {
		_, _, err := c.CallTool(ctx, "whatever", nil)
		done <- err
	}()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected an error from the cancelled context, got nil")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("CallTool did not return promptly after context cancellation while queued")
	}
}

// TestClassifyToolResult_IsErrorBecomesGoError guards against a regression
// where a tool-level failure (CallToolResult.IsError, distinct from a
// JSON-RPC transport error) was silently treated as success: the RPC
// succeeding does not mean the tool call succeeded.
func TestClassifyToolResult_IsErrorBecomesGoError(t *testing.T) {
	result := &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{
			mcp.TextContent{Type: "text", Text: "file not found"},
		},
	}
	text, err := classifyToolResult("read_file", result)
	if err == nil {
		t.Fatal("expected a non-nil error when IsError is true")
	}
	if !strings.Contains(err.Error(), "file not found") {
		t.Fatalf("expected error to include the tool's message, got %q", err.Error())
	}
	if text != "file not found" {
		t.Fatalf("expected text to still be extracted, got %q", text)
	}
}

func TestClassifyToolResult_SuccessStaysNilError(t *testing.T) {
	result := &mcp.CallToolResult{
		IsError: false,
		Content: []mcp.Content{
			mcp.TextContent{Type: "text", Text: "42 lines written"},
		},
	}
	text, err := classifyToolResult("write_file", result)
	if err != nil {
		t.Fatalf("expected nil error for a successful result, got %v", err)
	}
	if text != "42 lines written" {
		t.Fatalf("unexpected text: %q", text)
	}
}

func TestClassifyToolResult_NilResult(t *testing.T) {
	text, err := classifyToolResult("noop", nil)
	if err != nil {
		t.Fatalf("expected nil error for a nil result, got %v", err)
	}
	if text != "" {
		t.Fatalf("expected empty text for a nil result, got %q", text)
	}
}

// TestExtractRich_ImageBecomesAttachment 守住「截图不再以 base64 进上下文」：
// 图片内容必须抽成附件 + 文本占位，旧实现会 json.Marshal 整个结果把 base64 全塞进去。
func TestExtractRich_ImageBecomesAttachment(t *testing.T) {
	const pngB64 = "iVBORw0KGgoAAAANSUhEUg=="
	result := &mcp.CallToolResult{
		Content: []mcp.Content{
			mcp.TextContent{Type: "text", Text: "截图如下"},
			mcp.ImageContent{Type: "image", MIMEType: "image/png", Data: pngB64},
		},
	}
	rich := extractRich(result)
	if len(rich.Attachments) != 1 {
		t.Fatalf("expected 1 attachment, got %d", len(rich.Attachments))
	}
	if rich.Attachments[0].MIMEType != "image/png" || rich.Attachments[0].Data != pngB64 {
		t.Fatalf("unexpected attachment: %+v", rich.Attachments[0])
	}
	if strings.Contains(rich.Text, pngB64) {
		t.Fatalf("base64 must not leak into text: %q", rich.Text)
	}
	for _, want := range []string{"截图如下", "[图片", "image/png"} {
		if !strings.Contains(rich.Text, want) {
			t.Errorf("text missing %q: %q", want, rich.Text)
		}
	}
}

// TestExtractRich_EmbeddedBlobResource: 嵌入资源的 blob 同样要落成附件。
func TestExtractRich_EmbeddedBlobResource(t *testing.T) {
	result := &mcp.CallToolResult{
		Content: []mcp.Content{
			mcp.EmbeddedResource{
				Type: "resource",
				Resource: mcp.BlobResourceContents{
					URI:      "file:///tmp/a.bin",
					MIMEType: "application/octet-stream",
					Blob:     "AAAA",
				},
			},
			mcp.EmbeddedResource{
				Type: "resource",
				Resource: mcp.TextResourceContents{
					URI:  "file:///tmp/a.txt",
					Text: "hello",
				},
			},
		},
	}
	rich := extractRich(result)
	if len(rich.Attachments) != 1 {
		t.Fatalf("expected 1 attachment, got %d", len(rich.Attachments))
	}
	if rich.Attachments[0].Data != "AAAA" || rich.Attachments[0].Name != "file:///tmp/a.bin" {
		t.Fatalf("unexpected attachment: %+v", rich.Attachments[0])
	}
	if !strings.Contains(rich.Text, "hello") {
		t.Fatalf("text resource content should stay inline: %q", rich.Text)
	}
}

// TestExtractRich_NoContentFallsBackToJSON: 完全没有 content 时保持旧兜底。
func TestExtractRich_NoContentFallsBackToJSON(t *testing.T) {
	rich := extractRich(&mcp.CallToolResult{})
	if !strings.Contains(rich.Text, "\"content\"") {
		t.Fatalf("expected JSON fallback, got %q", rich.Text)
	}
	if len(rich.Attachments) != 0 {
		t.Fatalf("expected no attachments, got %d", len(rich.Attachments))
	}
}
