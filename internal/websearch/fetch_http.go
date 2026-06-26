package websearch

import (
	"context"
	"fmt"
	"net/http"

	"github.com/PuerkitoBio/goquery"
)

func fetchWithHTTP(ctx context.Context, pageURL string) (PageContent, error) {
	client := &http.Client{Timeout: fetchTimeout}
	body, status, err := fetchSearchPage(ctx, client, pageURL, "en-US,en;q=0.9,zh-CN;q=0.8")
	if err != nil {
		return PageContent{}, fmt.Errorf("http fetch %s: %w", pageURL, err)
	}
	if status != http.StatusOK {
		return PageContent{}, fmt.Errorf("http fetch %s: status %d", pageURL, status)
	}

	doc, err := parseHTML(body)
	if err != nil {
		return PageContent{}, fmt.Errorf("http parse %s: %w", pageURL, err)
	}

	title := trimText(doc.Find("title").First().Text())
	text := extractReadableText(doc)
	if text == "" {
		return PageContent{}, fmt.Errorf("http fetch %s: no readable text", pageURL)
	}
	if title == "" {
		title = pageURL
	}

	text, truncated := truncateRunes(text, maxFetchChars)
	return PageContent{
		URL:       pageURL,
		Title:     title,
		Text:      text,
		Truncated: truncated,
	}, nil
}

func extractReadableText(doc *goquery.Document) string {
	doc.Find("script, style, noscript, svg, iframe, nav, footer, header").Remove()
	for _, sel := range []string{"article", "main", "[role=main]", "#content", ".content", "body"} {
		if text := trimText(doc.Find(sel).First().Text()); len(text) >= 80 {
			return text
		}
	}
	return trimText(doc.Text())
}
