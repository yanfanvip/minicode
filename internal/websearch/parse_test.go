package websearch

import "testing"

// These tests exercise each engine's pure HTML-parsing function against a
// small synthetic fixture matching its own selectors — they cannot verify
// the selectors still match the real, live site (no network access here),
// but they lock in the extraction logic itself (title/link/snippet,
// maxResults, relative-link resolution) so a future refactor can't silently
// break it, and they document the HTML shape each parser expects.

func TestParseBaiduDoc(t *testing.T) {
	html := `<div id="content_left">
		<div class="result c-container">
			<h3><a href="https://a.example/1">Result One</a></h3>
			<div class="c-abstract">First snippet</div>
		</div>
		<div class="result c-container">
			<h3><a href="https://a.example/2">Result Two</a></h3>
			<div class="c-abstract">Second snippet</div>
		</div>
	</div>`
	doc, err := parseHTML(html)
	if err != nil {
		t.Fatal(err)
	}
	results := parseBaiduDoc(doc, 10)
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d: %+v", len(results), results)
	}
	if results[0].Title != "Result One" || results[0].URL != "https://a.example/1" || results[0].Snippet != "First snippet" {
		t.Errorf("unexpected first result: %+v", results[0])
	}
	if results[0].Engine != "baidu" {
		t.Errorf("expected engine baidu, got %q", results[0].Engine)
	}
}

func TestParseBaiduDoc_RespectsMaxResults(t *testing.T) {
	html := `<div id="content_left">
		<div class="result c-container"><h3><a href="https://a.example/1">One</a></h3></div>
		<div class="result c-container"><h3><a href="https://a.example/2">Two</a></h3></div>
		<div class="result c-container"><h3><a href="https://a.example/3">Three</a></h3></div>
	</div>`
	doc, err := parseHTML(html)
	if err != nil {
		t.Fatal(err)
	}
	if results := parseBaiduDoc(doc, 2); len(results) != 2 {
		t.Fatalf("expected maxResults=2 to cap output, got %d", len(results))
	}
}

func TestParseSogouDoc(t *testing.T) {
	html := `<div class="results">
		<div class="vrwrap">
			<h3><a href="/link?url=abc" data-shareurl="x">Sogou Result</a></h3>
			<div class="str-text-info">Sogou snippet</div>
		</div>
	</div>`
	doc, err := parseHTML(html)
	if err != nil {
		t.Fatal(err)
	}
	results := parseSogouDoc(doc, 10)
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d: %+v", len(results), results)
	}
	if results[0].Title != "Sogou Result" {
		t.Errorf("unexpected title: %q", results[0].Title)
	}
	if results[0].URL != "https://www.sogou.com/link?url=abc" {
		t.Errorf("expected relative link resolved against sogou.com, got %q", results[0].URL)
	}
	if results[0].Engine != "sogou" {
		t.Errorf("expected engine sogou, got %q", results[0].Engine)
	}
}

func TestParseBingDoc(t *testing.T) {
	html := `<div id="b_results">
		<li class="b_algo">
			<h2><a href="https://a.example/1">Bing Result</a></h2>
			<div class="b_caption"><p>Bing snippet</p></div>
		</li>
	</div>`
	doc, err := parseHTML(html)
	if err != nil {
		t.Fatal(err)
	}
	results := parseBingDoc(doc, 10)
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d: %+v", len(results), results)
	}
	if results[0].Title != "Bing Result" || results[0].URL != "https://a.example/1" {
		t.Errorf("unexpected result: %+v", results[0])
	}
	if results[0].Engine != "bing-cn" {
		t.Errorf("expected engine bing-cn, got %q", results[0].Engine)
	}
}

func TestParseSo360Doc(t *testing.T) {
	html := `<li class="res-list">
		<h3 class="res-title"><a href="https://a.example/1">360 Result</a></h3>
		<p class="res-desc">360 snippet</p>
	</li>`
	doc, err := parseHTML(html)
	if err != nil {
		t.Fatal(err)
	}
	results := parseSo360Doc(doc, 10)
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d: %+v", len(results), results)
	}
	if results[0].Title != "360 Result" || results[0].URL != "https://a.example/1" || results[0].Snippet != "360 snippet" {
		t.Errorf("unexpected result: %+v", results[0])
	}
	if results[0].Engine != "so360" {
		t.Errorf("expected engine so360, got %q", results[0].Engine)
	}
}

func TestParseSo360Doc_ResolvesRelativeLink(t *testing.T) {
	html := `<li class="res-list">
		<h3 class="res-title"><a href="/link?u=abc">Relative Result</a></h3>
	</li>`
	doc, err := parseHTML(html)
	if err != nil {
		t.Fatal(err)
	}
	results := parseSo360Doc(doc, 10)
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}
	if results[0].URL != "https://www.so.com/link?u=abc" {
		t.Errorf("expected relative link resolved against so.com, got %q", results[0].URL)
	}
}
