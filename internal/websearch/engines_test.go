package websearch

import (
	"strings"
	"testing"
)

func TestBaiduEngineParse(t *testing.T) {
	html := `<!DOCTYPE html><html><body>
<div id="content_left">
  <div class="result c-container">
    <h3><a href="https://example.com/a">示例标题 A</a></h3>
    <div class="c-abstract">这是摘要 A</div>
  </div>
  <div class="result c-container">
    <h3><a href="https://example.com/b">示例标题 B</a></h3>
    <div class="c-abstract">这是摘要 B</div>
  </div>
</div>
</body></html>`

	doc, err := parseHTML(html)
	if err != nil {
		t.Fatal(err)
	}
	results := parseBaiduDoc(doc, 10)
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}
	if results[0].Title != "示例标题 A" || results[0].Snippet != "这是摘要 A" {
		t.Fatalf("unexpected first result: %+v", results[0])
	}
}

func TestSogouEngineParse(t *testing.T) {
	html := `<!DOCTYPE html><html><body><div class="results">
<div class="vrwrap">
  <h3><a href="/link?url=http%3A%2F%2Fexample.com">搜狗标题</a></h3>
  <div class="str-text-info">搜狗摘要内容</div>
</div>
</div></body></html>`

	doc, err := parseHTML(html)
	if err != nil {
		t.Fatal(err)
	}
	results := parseSogouDoc(doc, 10)
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}
	if results[0].Title != "搜狗标题" || results[0].Snippet != "搜狗摘要内容" {
		t.Fatalf("unexpected result: %+v", results[0])
	}
	if !strings.HasPrefix(results[0].URL, "https://www.sogou.com") {
		t.Fatalf("url = %q", results[0].URL)
	}
}

func TestBingEngineParse(t *testing.T) {
	html := `<!DOCTYPE html><html><body><ol id="b_results">
<li class="b_algo">
  <h2><a href="https://example.com/bing">Bing 标题</a></h2>
  <div class="b_caption"><p>Bing 摘要</p></div>
</li>
</ol></body></html>`

	doc, err := parseHTML(html)
	if err != nil {
		t.Fatal(err)
	}
	results := parseBingDoc(doc, 10)
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}
	if results[0].Title != "Bing 标题" || results[0].Snippet != "Bing 摘要" {
		t.Fatalf("unexpected result: %+v", results[0])
	}
}

func TestEngineNames(t *testing.T) {
	names := EngineNames()
	if len(names) != 3 || names[0] != "baidu" || names[1] != "sogou" || names[2] != "bing" {
		t.Fatalf("unexpected engines: %v", names)
	}
}

func TestDedupeResults(t *testing.T) {
	in := []searchResult{
		{URL: "https://a.com", Title: "A"},
		{URL: "https://A.com/", Title: "A dup"},
		{URL: "https://b.com", Title: "B"},
	}
	out := dedupeResults(in, 5)
	if len(out) != 2 {
		t.Fatalf("expected 2 unique results, got %d", len(out))
	}
}
