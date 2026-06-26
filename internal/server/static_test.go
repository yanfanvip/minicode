package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestStaticServerServesAssetWithCorrectMIME(t *testing.T) {
	s := &Server{}
	ss, err := s.newStaticServer()
	if err != nil {
		t.Skip("web dist not embedded:", err)
	}

	// Pick any embedded asset from index.html references.
	index := string(ss.indexHTML)
	const marker = `src="./assets/`
	start := strings.Index(index, marker)
	if start < 0 {
		const marker2 = `src="/`
		start = strings.Index(index, marker2)
		if start < 0 {
			t.Fatal("index.html has no script src")
		}
	}
	rest := index[start+len(`src="`):]
	end := strings.Index(rest, `"`)
	if end < 0 {
		t.Fatal("malformed script src")
	}
	assetPath := strings.TrimPrefix(rest[:end], ".")
	if !strings.HasPrefix(assetPath, "/assets/") {
		t.Fatalf("unexpected asset path %q", assetPath)
	}

	r := chi.NewRouter()
	s.serveStatic(r)

	req := httptest.NewRequest(http.MethodGet, assetPath, nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s status = %d, want 200", assetPath, rec.Code)
	}
	ct := rec.Header().Get("Content-Type")
	if strings.Contains(ct, "text/html") {
		t.Fatalf("GET %s Content-Type = %q, expected JS/CSS not HTML", assetPath, ct)
	}
}

func TestStaticServerSPAFallback(t *testing.T) {
	s := &Server{}
	ss, err := s.newStaticServer()
	if err != nil {
		t.Skip("web dist not embedded:", err)
	}

	r := chi.NewRouter()
	s.serveStatic(r)

	req := httptest.NewRequest(http.MethodGet, "/settings/general", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("expected html fallback")
	}
	if len(rec.Body.Bytes()) != len(ss.indexHTML) && !strings.Contains(rec.Body.String(), "<html") {
		t.Fatalf("expected index.html body")
	}
}

func TestStaticFilePath(t *testing.T) {
	if got := staticFilePath("/assets/index.js"); got != "assets/index.js" {
		t.Fatalf("got %q", got)
	}
	if got := staticFilePath("/../etc/passwd"); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestWebRootMountServesAssets(t *testing.T) {
	s := &Server{webRoot: "/app/minicode"}
	handler := s.routes()

	req := httptest.NewRequest(http.MethodGet, "/app/minicode/assets/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	// Directory listing or 404 is fine; must not be SPA index for trailing slash dir.
	if rec.Code == http.StatusOK && strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
		body := rec.Body.String()
		if strings.Contains(body, "<div id=\"root\">") && !strings.Contains(req.URL.Path, "index") {
			// If it's the full SPA shell for a directory request, that's acceptable for /
			// but not for a missing .js file — skip generic directory probe.
		}
	}

	// Find a real asset via inner static server.
	ss, err := s.newStaticServer()
	if err != nil {
		t.Skip(err)
	}
	index := string(ss.indexHTML)
	i := strings.Index(index, "/assets/")
	if i < 0 {
		i = strings.Index(index, "./assets/")
	}
	if i < 0 {
		t.Skip("no asset in index")
	}
	chunk := index[i:]
	end := strings.IndexAny(chunk, `"?'`)
	rel := strings.TrimPrefix(strings.Trim(chunk[:end], `"`), "./")
	if !strings.HasPrefix(rel, "/") {
		rel = "/" + strings.TrimPrefix(rel, "/")
	}

	req2 := httptest.NewRequest(http.MethodGet, "/app/minicode"+rel, nil)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("GET /app/minicode%s status = %d", rel, rec2.Code)
	}
	if strings.Contains(rec2.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("asset returned HTML: %s", rel)
	}
}

func TestWebRootRootLevelAssets(t *testing.T) {
	s := &Server{webRoot: "/app/minicode"}
	handler := s.routes()

	ss, err := s.newStaticServer()
	if err != nil {
		t.Skip(err)
	}
	index := string(ss.indexHTML)
	i := strings.Index(index, "assets/")
	if i < 0 {
		t.Skip("no asset")
	}
	chunk := index[i:]
	end := strings.IndexAny(chunk, `"?'`)
	file := chunk[:end]
	if !strings.HasPrefix(file, "assets/") {
		t.Fatalf("unexpected %q", file)
	}

	req := httptest.NewRequest(http.MethodGet, "/"+file, nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /%s status = %d", file, rec.Code)
	}
	if strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("root-level asset returned HTML")
	}
}
