package server

import (
	"bytes"
	"compress/gzip"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/prasenjeet-symon/minicode/web"
)

// staticContentTypes pins the types the UI cannot load under a wrong one. On
// Windows mime.TypeByExtension answers from the registry, where a stray
// HKCR\.js\Content Type is enough to make the browser refuse every script.
var staticContentTypes = map[string]string{
	".js":    "text/javascript; charset=utf-8",
	".mjs":   "text/javascript; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".html":  "text/html; charset=utf-8",
	".json":  "application/json",
	".svg":   "image/svg+xml",
	".map":   "application/json",
	".wasm":  "application/wasm",
	".ttf":   "font/ttf",
	".woff":  "font/woff",
	".woff2": "font/woff2",
}

func staticContentType(filePath string) string {
	ext := strings.ToLower(path.Ext(filePath))
	if ctype, ok := staticContentTypes[ext]; ok {
		return ctype
	}
	return mime.TypeByExtension(ext)
}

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
		// Compressible assets are embedded only in their gzip form, so a miss here
		// is the normal case for scripts and stylesheets.
		return ss.tryServeGzipped(w, r, filePath)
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

// tryServeGzipped serves filePath from its embedded `.gz` companion.
//
// The bytes go out as they are stored when the client accepts gzip, which is every
// browser; anything else gets them decompressed here. Either way the Content-Type
// comes from the original name, not from the .gz.
func (ss *staticServer) tryServeGzipped(w http.ResponseWriter, r *http.Request, filePath string) bool {
	f, err := ss.sub.Open(filePath + ".gz")
	if err != nil {
		return false
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || info.IsDir() {
		return false
	}

	if ctype := staticContentType(filePath); ctype != "" {
		w.Header().Set("Content-Type", ctype)
	}
	// The same URL has two representations, so caches must key on the encoding.
	w.Header().Add("Vary", "Accept-Encoding")

	// When a web root prefix is active, Vite's runtime Rs() function hardcodes
	// absolute paths (e.g. "/assets/foo.js") which bypass <base href>. We need
	// to rewrite these to relative paths so the browser resolves them against
	// the current module URL and thus inherits the web root prefix.
	needRewrite := ss.webRoot != "" && strings.HasSuffix(filePath, ".js")

	if !acceptsGzip(r) {
		zr, err := gzip.NewReader(f)
		if err != nil {
			return false
		}
		defer zr.Close()
		if r.Method == http.MethodHead {
			return true
		}
		if needRewrite {
			if _, err := io.Copy(w, newJSPathRewriter(zr)); err != nil {
				slog.Debug("static: gzip decode+rewrite to client failed", "file", filePath, "err", err)
			}
		} else {
			if _, err := io.Copy(w, zr); err != nil {
				slog.Debug("static: gzip decode to client failed", "file", filePath, "err", err)
			}
		}
		return true
	}

	w.Header().Set("Content-Encoding", "gzip")
	if needRewrite {
		// We must read, rewrite, and serve the bytes; raw gzip passthrough is not possible.
		data, err := io.ReadAll(f)
		if err != nil {
			slog.Debug("static: gzip read for rewrite failed", "file", filePath, "err", err)
			return false
		}
		zr, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return false
		}
		defer zr.Close()
		rewritten := rewriteViteJSPaths(zr)
		gzipped, err := gzipCompress(rewritten)
		if err != nil {
			return false
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(gzipped)))
		w.Write(gzipped)
		return true
	}

	if seeker, ok := f.(io.ReadSeeker); ok {
		// ServeContent gives conditional and range handling; the stored bytes are the
		// representation those apply to.
		http.ServeContent(w, r, filePath, time.Time{}, seeker)
		return true
	}
	if r.Method == http.MethodHead {
		return true
	}
	if _, err := io.Copy(w, f); err != nil {
		slog.Debug("static: gzip passthrough failed", "file", filePath, "err", err)
	}
	return true
}

func acceptsGzip(r *http.Request) bool {
	for _, v := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		if strings.EqualFold(strings.TrimSpace(strings.SplitN(v, ";", 2)[0]), "gzip") {
			return true
		}
	}
	return false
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

// rewriteViteJSPaths reads JS content from r and rewrites Vite's Rs() function
// from returning absolute paths ("/"+e) to relative paths (e) so that <base href>
// can properly resolve them under a web root prefix.
func rewriteViteJSPaths(r io.Reader) []byte {
	in, err := io.ReadAll(r)
	if err != nil {
		return in
	}
	out := string(in)
	// Vite emits: const Rs=function(e){return"/"+e}
	// We rewrite to: const Rs=function(e){return e}
	out = strings.Replace(out, `const Rs=function(e){return"/"+e}`, `const Rs=function(e){return e}`, 1)
	return []byte(out)
}

// jsPathRewriter wraps an io.Reader and rewrites Vite JS paths on the fly.
type jsPathRewriter struct {
	r       io.Reader
	rewritten bool
	buf     []byte
	off     int
}

func newJSPathRewriter(r io.Reader) *jsPathRewriter {
	return &jsPathRewriter{r: r}
}

func (j *jsPathRewriter) Read(p []byte) (int, error) {
	if !j.rewritten {
		j.buf = rewriteViteJSPaths(j.r)
		j.rewritten = true
	}
	if j.off >= len(j.buf) {
		return 0, io.EOF
	}
	n := copy(p, j.buf[j.off:])
	j.off += n
	return n, nil
}

func gzipCompress(data []byte) ([]byte, error) {
	var buf bytes.Buffer
	gz, err := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	if err != nil {
		return nil, err
	}
	if _, err := gz.Write(data); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
