package websearch

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/PuerkitoBio/goquery"
)

type baiduEngine struct {
	client *http.Client
}

func newBaiduEngine() *baiduEngine {
	return &baiduEngine{client: newSearchHTTPClient()}
}

func (b *baiduEngine) Name() string { return "baidu" }

func (b *baiduEngine) Search(ctx context.Context, query string, maxResults int) ([]searchResult, error) {
	if maxResults < 1 {
		maxResults = 10
	}
	searchURL := fmt.Sprintf("https://www.baidu.com/s?wd=%s&rn=%d", url.QueryEscape(query), maxResults)

	body, status, err := fetchSearchPage(ctx, b.client, searchURL, "zh-CN,zh;q=0.9,en;q=0.8")
	if err != nil {
		return nil, fmt.Errorf("baidu fetch failed: %w", err)
	}
	if err := validateSearchHTML(b.Name(), status, body); err != nil {
		return nil, err
	}

	doc, err := parseHTML(body)
	if err != nil {
		return nil, fmt.Errorf("baidu parse failed: %w", err)
	}

	results := parseBaiduDoc(doc, maxResults)
	if len(results) == 0 {
		return nil, fmt.Errorf("baidu returned zero results")
	}
	return results, nil
}

func parseBaiduDoc(doc *goquery.Document, maxResults int) []searchResult {
	var results []searchResult
	selectors := []string{
		"#content_left .result.c-container",
		"#content_left .c-container",
		"#content_left .result",
	}
	for _, sel := range selectors {
		doc.Find(sel).Each(func(_ int, s *goquery.Selection) {
			if len(results) >= maxResults {
				return
			}
			titleElem := s.Find("h3 a, .t a, a[data-click]").First()
			title := trimText(titleElem.Text())
			link, _ := titleElem.Attr("href")
			snippet := trimText(firstNonEmpty(
				s.Find(".c-abstract").Text(),
				s.Find("[class*='abstract']").Text(),
			))
			appendResult(&results, maxResults, title, link, snippet, "baidu")
		})
		if len(results) > 0 {
			break
		}
	}
	return results
}
