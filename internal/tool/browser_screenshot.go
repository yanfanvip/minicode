package tool

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/browser"
)

const browserScreenshotTimeout = 60 * time.Second

// BrowserScreenshotTool renders a URL in a real, JS-executing headless
// browser (Lightpanda's CDP server, see internal/browser) and returns a PNG
// screenshot. Unlike fetch_page/browser_search, there is no HTTP fallback —
// a screenshot fundamentally requires an actual rendering engine.
type BrowserScreenshotTool struct{}

func (BrowserScreenshotTool) ID() string { return "browser_screenshot" }
func (BrowserScreenshotTool) Description() string {
	return "在真实浏览器中渲染指定网页并截图（PNG），用于查看页面视觉效果/布局/渲染结果。需要 Lightpanda 可用（详见 README），不支持时会返回明确错误而非静默失败。"
}
func (BrowserScreenshotTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"url": {"type": "string", "description": "要截图的网页地址（http/https）"}
		},
		"required": ["url"]
	}`)
}

func (BrowserScreenshotTool) Execute(ctx context.Context, args json.RawMessage, tctx Context) (Result, error) {
	var input struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return Result{}, fmt.Errorf("parse args: %w", err)
	}

	shotCtx, cancel := context.WithTimeout(ctx, browserScreenshotTimeout)
	defer cancel()

	page, err := browser.Open(shotCtx, input.URL)
	if err != nil {
		return Result{}, fmt.Errorf("open %s: %w", input.URL, err)
	}
	defer page.Close()

	title, _ := page.Title(shotCtx)
	if title == "" {
		title = input.URL
	}

	png, err := page.Screenshot(shotCtx)
	if err != nil {
		return Result{}, fmt.Errorf("screenshot %s: %w", input.URL, err)
	}

	output := fmt.Sprintf("已截图：%s（%d 字节 PNG）", input.URL, len(png))
	if !tctx.ModelSupportsImages {
		output += "\n注意：当前模型不支持图片输入，无法查看截图内容，只能确认截图已生成。"
	}

	return Result{
		Title:  title,
		Output: output,
		Image: &ResultImage{
			MediaType: "image/png",
			Data:      base64.StdEncoding.EncodeToString(png),
		},
	}, nil
}
