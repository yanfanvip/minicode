package server

import (
	"io/fs"
	"net/http"
	"strings"

	"github.com/prasenjeet-symon/minicode/web"
)

func (s *Server) serveStatic(r chiRouter) {
	sub, err := fs.Sub(web.DistFS, "dist")
	if err != nil {
		r.Get("/*", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(`<!DOCTYPE html>
<html>
<head><title>MiniCode</title></head>
<body>
<h1>MiniCode</h1>
<p>Server is running. Web UI not built.</p>
</body>
</html>`))
		})
		return
	}

	// Read index.html once for SPA fallback
	indexHTML, err := fs.ReadFile(sub, "index.html")
	if err != nil {
		indexHTML = []byte("<!DOCTYPE html><html><body><h1>MiniCode</h1></body></html>")
	}
	indexHTML = s.injectWebRootHTML(indexHTML)

	fileServer := http.FileServer(http.FS(sub))

	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		// Try to serve static assets first
		if r.URL.Path != "/" {
			// Check if a static file exists
			filePath := r.URL.Path[1:] // strip leading /
			if f, err := sub.Open(filePath); err == nil {
				f.Close()
				fileServer.ServeHTTP(w, r)
				return
			}
		}
		// SPA fallback: serve index.html for all other routes
		w.Header().Set("Content-Type", "text/html")
		w.Write(indexHTML)
	})
}

func (s *Server) injectWebRootHTML(indexHTML []byte) []byte {
	if s.webRoot == "" {
		return indexHTML
	}
	prefix := s.webRoot
	inject := `<base href="` + prefix + `/"><script>window.__MINICODE_WEBROOT__="` + prefix + `";</script>`
	html := string(indexHTML)
	if strings.Contains(html, "<head>") {
		html = strings.Replace(html, "<head>", "<head>"+inject, 1)
	}
	// Vite emits root-absolute URLs (/assets/…). HTML <base> does not rewrite those.
	html = prefixRootAbsoluteAttrs(html, prefix)
	return []byte(html)
}

// prefixRootAbsoluteAttrs rewrites href="/…" and src="/…" to include the web root prefix.
func prefixRootAbsoluteAttrs(html, prefix string) string {
	for _, attr := range []string{"href", "src"} {
		search := attr + `="/`
		repl := attr + `="` + prefix + `/`
		var b strings.Builder
		rest := html
		trim := strings.TrimPrefix(prefix, "/")
		for {
			i := strings.Index(rest, search)
			if i < 0 {
				b.WriteString(rest)
				break
			}
			b.WriteString(rest[:i])
			pathStart := i + len(search)
			// Skip paths already prefixed (e.g. href="/app/minicode/assets/…").
			if strings.HasPrefix(rest[pathStart:], trim+"/") {
				b.WriteString(search)
			} else {
				b.WriteString(repl)
			}
			rest = rest[pathStart:]
		}
		html = b.String()
	}
	return html
}

type chiRouter interface {
	Get(pattern string, handler http.HandlerFunc)
	NotFound(handler http.HandlerFunc)
}