package tool

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestBrowserScreenshotTool_CapturesImage(t *testing.T) {
	srv := newFakeCDPServer(t, "<html><body>irrelevant for screenshot</body></html>")
	t.Setenv("MINICODE_LIGHTPANDA_CDP_URL", srv.URL)
	t.Setenv("MINICODE_BROWSER_SETTLE_MS", "0")

	args, _ := json.Marshal(map[string]string{"url": "https://example.com/"})
	result, err := BrowserScreenshotTool{}.Execute(context.Background(), args, Context{ModelSupportsImages: true})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if result.Image == nil {
		t.Fatal("expected a Result.Image")
	}
	if result.Image.MediaType != "image/png" {
		t.Fatalf("unexpected media type: %q", result.Image.MediaType)
	}
	want, _ := base64.StdEncoding.DecodeString(tiny1x1PNGBase64)
	got, err := base64.StdEncoding.DecodeString(result.Image.Data)
	if err != nil {
		t.Fatalf("decode result image data: %v", err)
	}
	if string(got) != string(want) {
		t.Fatal("screenshot bytes did not match the fake PNG")
	}
	if result.Title != "Fake Title" {
		t.Fatalf("unexpected title: %q", result.Title)
	}
}

func TestBrowserScreenshotTool_NotesWhenModelLacksVision(t *testing.T) {
	srv := newFakeCDPServer(t, "<html></html>")
	t.Setenv("MINICODE_LIGHTPANDA_CDP_URL", srv.URL)
	t.Setenv("MINICODE_BROWSER_SETTLE_MS", "0")

	args, _ := json.Marshal(map[string]string{"url": "https://example.com/"})
	result, err := BrowserScreenshotTool{}.Execute(context.Background(), args, Context{ModelSupportsImages: false})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.Contains(result.Output, "不支持图片输入") {
		t.Fatalf("expected a note about missing vision support, got %q", result.Output)
	}
}

func TestBrowserScreenshotTool_CDPUnavailableReturnsClearError(t *testing.T) {
	t.Setenv("MINICODE_LIGHTPANDA_CDP_URL", "http://127.0.0.1:1")
	args, _ := json.Marshal(map[string]string{"url": "https://example.com/"})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err := BrowserScreenshotTool{}.Execute(ctx, args, Context{})
	if err == nil {
		t.Fatal("expected an error when the CDP server is unreachable")
	}
}

func TestBrowserScreenshotTool_ID(t *testing.T) {
	if id := (BrowserScreenshotTool{}).ID(); id != "browser_screenshot" {
		t.Fatalf("expected ID browser_screenshot, got %q", id)
	}
}
