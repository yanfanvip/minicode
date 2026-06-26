package server

import (
	"bytes"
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
	inject := `<base href="` + s.webRoot + `/"><script>window.__MINICODE_WEBROOT__="` + s.webRoot + `";</script>`
	html := string(indexHTML)
	if strings.Contains(html, "<head>") {
		return []byte(strings.Replace(html, "<head>", "<head>"+inject, 1))
	}
	return bytes.Join([][]byte{indexHTML, []byte(inject)}, nil)
}

type chiRouter interface {
	Get(pattern string, handler http.HandlerFunc)
	NotFound(handler http.HandlerFunc)
}