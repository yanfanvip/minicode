package websearch

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/PuerkitoBio/goquery"
)

type bingEngine struct {
	client *http.Client
}

func newBingEngine() *bingEngine {
	return &bingEngine{client: newSearchHTTPClient()}
}

func (b *bingEngine) Name() string { return "bing-cn" }

func (b *bingEngine) Search(ctx context.Context, query string, maxResults int) ([]searchResult, error) {
	if maxResults < 1 {
		maxResults = 10
	}
	// cn.bing.com (Bing China) instead of www.bing.com: same engine/markup,
	// but serves mainland-China-permitted results and defaults to zh-CN,
	// which is what "domestic search" callers actually want.
	searchURL := fmt.Sprintf("https://cn.bing.com/search?q=%s&mkt=zh-CN", url.QueryEscape(query))

	body, status, err := fetchSearchPage(ctx, b.client, searchURL, "zh-CN,zh;q=0.9,en;q=0.8")
	if err != nil {
		return nil, fmt.Errorf("bing-cn fetch failed: %w", err)
	}
	if err := validateSearchHTML(b.Name(), status, body); err != nil {
		return nil, err
	}

	doc, err := parseHTML(body)
	if err != nil {
		return nil, fmt.Errorf("bing-cn parse failed: %w", err)
	}

	results := parseBingDoc(doc, maxResults)
	if len(results) == 0 {
		return nil, fmt.Errorf("bing-cn returned zero results")
	}
	return results, nil
}

func parseBingDoc(doc *goquery.Document, maxResults int) []searchResult {
	var results []searchResult
	doc.Find(".b_algo, li.b_algo").Each(func(_ int, s *goquery.Selection) {
		if len(results) >= maxResults {
			return
		}
		titleElem := s.Find("h2 a").First()
		if titleElem.Length() == 0 {
			titleElem = s.Find("a").First()
		}
		title := trimText(titleElem.Text())
		link, _ := titleElem.Attr("href")
		snippet := trimText(firstNonEmpty(
			s.Find(".b_caption p").Text(),
			s.Find(".b_caption").Text(),
			s.Find("p").First().Text(),
		))
		appendResult(&results, maxResults, title, link, snippet, "bing-cn")
	})

	if len(results) > 0 {
		return results
	}

	doc.Find("#b_results h2").Each(func(_ int, s *goquery.Selection) {
		if len(results) >= maxResults {
			return
		}
		linkElem := s.Find("a").First()
		title := trimText(linkElem.Text())
		link, _ := linkElem.Attr("href")
		appendResult(&results, maxResults, title, link, "", "bing-cn")
	})
	return results
}
