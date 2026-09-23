package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/session"
)

// BrowserSearchFunc runs one web research pipeline per user message.
type BrowserSearchFunc func(ctx context.Context, sessionID session.SessionID, query string) (string, error)

const browserSearchTimeout = 240 * time.Second

// BrowserSearchTool searches the web once per user message: top 20 ranked
// results + top 3 page fetches. Part of the browser tool family alongside
// fetch_page (single-page view), browser_screenshot, and browser_extract —
// renamed from web_search now that it's one of several browser capabilities
// rather than the only one.
type BrowserSearchTool struct {
	Run BrowserSearchFunc
}

func (BrowserSearchTool) ID() string { return "browser_search" }
func (BrowserSearchTool) Description() string {
	return "每条用户消息执行一次网络搜索（百度/搜狗/Bing）。返回最多 20 条排序结果并自动抓取最相关的 3 个页面。同一用户请求不要重复调用；需要单独查看某个具体网页用 fetch_page。"
}
func (BrowserSearchTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"query": {
				"type": "string",
				"description": "搜索查询词——要精准具体；每条用户消息只允许一次网络搜索"
			}
		},
		"required": ["query"]
	}`)
}

func (t BrowserSearchTool) Execute(ctx context.Context, args json.RawMessage, tctx Context) (Result, error) {
	var input struct {
		Query string `json:"query"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return Result{}, fmt.Errorf("parse args: %w", err)
	}
	if strings.TrimSpace(input.Query) == "" {
		return Result{Output: "query 参数是必需的"}, nil
	}

	searchCtx, cancel := context.WithTimeout(ctx, browserSearchTimeout)
	defer cancel()

	output, err := t.Run(searchCtx, tctx.SessionID, input.Query)
	if err != nil {
		return Result{Output: fmt.Sprintf("搜索失败：%s", err)}, nil
	}

	return Result{
		Title:  input.Query,
		Output: LimitToolOutput(output),
	}, nil
}
