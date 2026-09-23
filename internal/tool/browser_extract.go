package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/prasenjeet-symon/minicode/internal/browser"
)

const (
	browserExtractTimeout = 60 * time.Second
	// browserExtractMaxMatches caps how many matched elements are returned,
	// mirroring GrepMaxMatches' role of bounding runaway output.
	browserExtractMaxMatches = 100
)

// extractedElement is one CSS-selector match: its trimmed text content, and
// — when the caller asked for one — a specific attribute's value.
type extractedElement struct {
	Text string  `json:"text"`
	Attr *string `json:"attr,omitempty"`
}

// BrowserExtractTool runs a CSS selector against a page's DOM and returns
// each match's text (and optionally one attribute) as structured JSON — for
// pulling specific data out of a page (table rows, links, prices, list
// items) rather than reading the whole thing as prose.
//
// It prefers the post-JavaScript DOM via Lightpanda's CDP server (so it can
// see content a client-side framework renders), but degrades gracefully to
// a plain HTTP GET + static HTML parse when CDP is unavailable — unlike
// browser_screenshot, selector-based extraction is still useful without a
// real rendering engine for any page that doesn't depend on JS for the
// requested content.
type BrowserExtractTool struct{}

func (BrowserExtractTool) ID() string { return "browser_extract" }
func (BrowserExtractTool) Description() string {
	return "用 CSS 选择器从网页中提取结构化数据（如表格行、链接、列表项），返回 JSON 数组。优先使用 Lightpanda 渲染后的 DOM（能看到 JS 生成的内容），不可用时降级为静态 HTML 解析。"
}
func (BrowserExtractTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"url": {"type": "string", "description": "要提取数据的网页地址（http/https）"},
			"selector": {"type": "string", "description": "CSS 选择器，例如 \"table.data tr\"、\"a.product-link\"、\".price\""},
			"attr": {"type": "string", "description": "可选：每个匹配元素要提取的属性名（如 href、src）；不填则只提取文本内容"},
			"limit": {"type": "number", "description": "最多返回多少个匹配（默认 100）"}
		},
		"required": ["url", "selector"]
	}`)
}

func (BrowserExtractTool) Execute(ctx context.Context, args json.RawMessage, tctx Context) (Result, error) {
	var input struct {
		URL      string `json:"url"`
		Selector string `json:"selector"`
		Attr     string `json:"attr"`
		Limit    int    `json:"limit"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return Result{}, fmt.Errorf("parse args: %w", err)
	}
	if strings.TrimSpace(input.Selector) == "" {
		return Result{}, fmt.Errorf("selector 是必需的")
	}
	limit := input.Limit
	if limit <= 0 || limit > browserExtractMaxMatches {
		limit = browserExtractMaxMatches
	}

	extractCtx, cancel := context.WithTimeout(ctx, browserExtractTimeout)
	defer cancel()

	html, source, err := renderedHTML(extractCtx, input.URL)
	if err != nil {
		return Result{}, fmt.Errorf("fetch %s: %w", input.URL, err)
	}

	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err != nil {
		return Result{}, fmt.Errorf("parse html: %w", err)
	}

	sel := doc.Find(input.Selector)
	total := sel.Length()
	var matches []extractedElement
	sel.EachWithBreak(func(i int, s *goquery.Selection) bool {
		if i >= limit {
			return false
		}
		el := extractedElement{Text: strings.Join(strings.Fields(s.Text()), " ")}
		if input.Attr != "" {
			if v, ok := s.Attr(input.Attr); ok {
				el.Attr = &v
			}
		}
		matches = append(matches, el)
		return true
	})

	out, err := json.MarshalIndent(matches, "", "  ")
	if err != nil {
		return Result{}, fmt.Errorf("encode result: %w", err)
	}
	output := string(out)
	if total > len(matches) {
		output += fmt.Sprintf("\n\n[还有 %d 个匹配未返回 — 缩小 selector 范围或提高 limit]", total-len(matches))
	}

	return Result{
		Title:  fmt.Sprintf("%s（%s，%d 个匹配来自%s）", input.URL, input.Selector, total, source),
		Output: LimitToolOutputForTool("browser_extract", output),
	}, nil
}

// renderedHTML returns rawURL's document HTML, preferring the post-JS DOM
// via a real browser and falling back to a plain HTTP GET of the static
// HTML when that's unavailable. source is a short human-readable label
// ("JS-rendered" / "static HTML") for the result title.
func renderedHTML(ctx context.Context, rawURL string) (html, source string, err error) {
	if page, openErr := browser.Open(ctx, rawURL); openErr == nil {
		defer page.Close()
		if h, evalErr := page.OuterHTML(ctx); evalErr == nil {
			return h, "JS-rendered", nil
		}
	}

	if err := browser.ValidatePageURL(rawURL); err != nil {
		return "", "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; minicode-browser-extract/1.0)")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("http status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", "", err
	}
	return string(body), "static HTML", nil
}
