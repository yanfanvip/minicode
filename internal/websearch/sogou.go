package websearch

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/PuerkitoBio/goquery"
)

type sogouEngine struct {
	client *http.Client
}

func newSogouEngine() *sogouEngine {
	return &sogouEngine{client: newSearchHTTPClient()}
}

func (s *sogouEngine) Name() string { return "sogou" }

func (s *sogouEngine) Search(ctx context.Context, query string, maxResults int) ([]searchResult, error) {
	if maxResults < 1 {
		maxResults = 10
	}
	searchURL := fmt.Sprintf("https://www.sogou.com/web?query=%s", url.QueryEscape(query))

	body, status, err := fetchSearchPage(ctx, s.client, searchURL, "zh-CN,zh;q=0.9,en;q=0.8")
	if err != nil {
		return nil, fmt.Errorf("sogou fetch failed: %w", err)
	}
	if err := validateSearchHTML(s.Name(), status, body); err != nil {
		return nil, err
	}

	doc, err := parseHTML(body)
	if err != nil {
		return nil, fmt.Errorf("sogou parse failed: %w", err)
	}

	results := parseSogouDoc(doc, maxResults)
	if len(results) == 0 {
		return nil, fmt.Errorf("sogou returned zero results")
	}
	return results, nil
}

func parseSogouDoc(doc *goquery.Document, maxResults int) []searchResult {
	var results []searchResult
	selectors := []string{
		".results .vrwrap",
		".results .rb",
		"#main .results div[class*='result']",
	}
	for _, sel := range selectors {
		doc.Find(sel).Each(func(_ int, item *goquery.Selection) {
			if len(results) >= maxResults {
				return
			}
			titleElem := item.Find("h3 a, .vr-title a, a[data-shareurl]").First()
			title := trimText(titleElem.Text())
			link, _ := titleElem.Attr("href")
			if link != "" && !strings.HasPrefix(link, "http") {
				link = "https://www.sogou.com" + link
			}
			snippet := trimText(firstNonEmpty(
				item.Find(".str-text-info").Text(),
				item.Find(".star-wiki").Text(),
				item.Find(".js_text").Text(),
				item.Find(".space-txt").Text(),
			))
			appendResult(&results, maxResults, title, link, snippet, "sogou")
		})
		if len(results) > 0 {
			break
		}
	}
	return results
}
