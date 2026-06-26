package server

import (
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/prasenjeet-symon/minicode/web"
)

type staticServer struct {
	sub        fs.FS
	indexHTML  []byte
	fileServer http.Handler
	webRoot    string
}

func (s *Server) newStaticServer() (*staticServer, error) {
	sub, err := fs.Sub(web.DistFS, "dist")
	if err != nil {
		return nil, err
	}

	indexHTML, err := fs.ReadFile(sub, "index.html")
	if err != nil {
		indexHTML = []byte("<!DOCTYPE html><html><body><h1>MiniCode</h1></body></html>")
	}
	indexHTML = s.injectWebRootHTML(indexHTML)

	return &staticServer{
		sub:        sub,
		indexHTML:  indexHTML,
		fileServer: http.FileServer(http.FS(sub)),
		webRoot:    s.webRoot,
	}, nil
}

func (s *Server) serveStatic(r chiRouter) {
	ss, err := s.newStaticServer()
	if err != nil {
		r.Get("/*", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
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

	r.Get("/assets/*", ss.serveAsset)
	r.Get("/favicon.svg", ss.serveAsset)
	r.Get("/favicon.ico", ss.serveAsset)
	r.NotFound(ss.serveSPA)
}

// staticAssetHandler serves embedded dist files at the server root (no webRoot prefix).
// Used when a reverse proxy strips the path prefix before forwarding.
func (s *Server) staticAssetHandler() http.Handler {
	ss, err := s.newStaticServer()
	if err != nil {
		return http.NotFoundHandler()
	}
	return http.HandlerFunc(ss.serveAsset)
}

func (ss *staticServer) serveAsset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.NotFound(w, r)
		return
	}
	if !ss.tryServeFile(w, r) {
		http.NotFound(w, r)
	}
}

func (ss *staticServer) serveSPA(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.NotFound(w, r)
		return
	}
	if ss.tryServeFile(w, r) {
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(ss.indexHTML)
}

func (ss *staticServer) tryServeFile(w http.ResponseWriter, r *http.Request) bool {
	filePath := ss.resolveStaticPath(r)
	if filePath == "" {
		return false
	}
	f, err := ss.sub.Open(filePath)
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		return false
	}

	// http.FileServer uses r.URL.Path; under chi.Mount the path is still prefixed.
	req := r
	if r.URL.Path != "/"+filePath {
		r2 := r.Clone(r.Context())
		u := *r.URL
		u.Path = "/" + filePath
		u.RawPath = ""
		r2.URL = &u
		req = r2
	}
	ss.fileServer.ServeHTTP(w, req)
	return true
}

// resolveStaticPath maps the request to a path inside the embedded dist/ tree.
// chi.Mount strips the mount prefix from RoutePath but leaves r.URL.Path unchanged.
func (ss *staticServer) resolveStaticPath(r *http.Request) string {
	if rc := chi.RouteContext(r.Context()); rc != nil {
		if p := strings.TrimSpace(rc.RoutePath); p != "" {
			if fp := staticFilePath(p); fp != "" {
				return fp
			}
		}
	}
	p := r.URL.Path
	if ss.webRoot != "" && strings.HasPrefix(p, ss.webRoot+"/") {
		p = strings.TrimPrefix(p, ss.webRoot)
	} else if ss.webRoot != "" && p == ss.webRoot {
		p = "/"
	}
	return staticFilePath(p)
}

func staticFilePath(urlPath string) string {
	p := strings.TrimPrefix(urlPath, "/")
	p = path.Clean(p)
	if p == "." || p == "" || strings.HasPrefix(p, "..") {
		return ""
	}
	return p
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
	// Vite may emit root-absolute URLs (/assets/…). HTML <base> does not rewrite those.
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
