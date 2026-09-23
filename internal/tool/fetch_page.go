package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/websearch"
)

const fetchPageTimeout = 90 * time.Second

// FetchPageTool renders a single URL to readable text/markdown — the
// single-page counterpart to browser_search's multi-result research pipeline.
// Reuses websearch.FetchURL, which already prefers Lightpanda (JS-rendering)
// and falls back to plain HTTP extraction when Lightpanda is unavailable, so
// this tool works even on platforms without a Lightpanda build.
//
// Tool ID and input shape ({"url": "..."}) are load-bearing: the agent loop's
// extractSearchSources (loop.go) matches on exactly "fetch_page" to collect
// cited source URLs for the Search agent's reference list.
type FetchPageTool struct{}

func (FetchPageTool) ID() string { return "fetch_page" }
func (FetchPageTool) Description() string {
	return "抓取单个网页并返回可读正文（Markdown/纯文本，优先 Lightpanda 渲染 JS，不可用时降级 HTTP 静态解析）。用于查看用户提到的具体链接，或深入阅读 browser_search 结果中的某一页。"
}
func (FetchPageTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"url": {"type": "string", "description": "要抓取的网页地址（http/https）"}
		},
		"required": ["url"]
	}`)
}

func (FetchPageTool) Execute(ctx context.Context, args json.RawMessage, tctx Context) (Result, error) {
	var input struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return Result{}, fmt.Errorf("parse args: %w", err)
	}

	fetchCtx, cancel := context.WithTimeout(ctx, fetchPageTimeout)
	defer cancel()

	page, err := websearch.FetchURL(fetchCtx, input.URL)
	if err != nil {
		return Result{}, fmt.Errorf("fetch %s: %w", input.URL, err)
	}

	output := page.Text
	if page.Truncated {
		output += "\n\n[content truncated]"
	}

	return Result{
		Title:  page.Title,
		Output: LimitToolOutputForTool("fetch_page", output),
	}, nil
}
