package server

import (
	"compress/gzip"
	"net/http"
	"strings"
	"sync"
)

// gzipResponseWriter wraps http.ResponseWriter to compress the response body.
//
// Whether to compress is decided on the first write rather than up front, because
// only then is it known what the handler did: one that set Content-Encoding itself
// — the static tree serves its assets already gzipped — must be passed through
// untouched, and compressing it again would produce a body no client can read.
type gzipResponseWriter struct {
	http.ResponseWriter
	gz          *gzip.Writer
	decided     bool
	passthrough bool
}

func (grw *gzipResponseWriter) decide() {
	if grw.decided {
		return
	}
	grw.decided = true
	if grw.Header().Get("Content-Encoding") != "" {
		grw.passthrough = true
		return
	}
	if isOpaqueContentType(grw.Header().Get("Content-Type")) {
		grw.passthrough = true
		return
	}
	grw.Header().Set("Content-Encoding", "gzip")
	// Remove Content-Length since compressed size is unknown.
	grw.Header().Del("Content-Length")
}

// opaqueContentTypes are formats that carry their own compression. Running them
// through gzip spends CPU per request to make the body slightly larger.
var opaqueContentTypes = map[string]struct{}{
	"font/woff": {}, "font/woff2": {},
	"image/png": {}, "image/jpeg": {}, "image/gif": {}, "image/webp": {},
	"image/avif": {}, "image/x-icon": {}, "image/vnd.microsoft.icon": {},
	"application/zip": {}, "application/gzip": {}, "application/x-gzip": {},
	"application/x-7z-compressed": {}, "application/pdf": {},
}

func isOpaqueContentType(ctype string) bool {
	if ctype == "" {
		return false
	}
	base := strings.ToLower(strings.TrimSpace(strings.SplitN(ctype, ";", 2)[0]))
	if _, ok := opaqueContentTypes[base]; ok {
		return true
	}
	// Media streams are container formats; the codec has already compressed them.
	return strings.HasPrefix(base, "video/") || strings.HasPrefix(base, "audio/")
}

// compressing reports whether anything was written through the gzip writer, which
// is the only case where it has to be closed to flush its trailer.
func (grw *gzipResponseWriter) compressing() bool {
	return grw.decided && !grw.passthrough
}

func (grw *gzipResponseWriter) WriteHeader(status int) {
	grw.decide()
	grw.ResponseWriter.WriteHeader(status)
}

func (grw *gzipResponseWriter) Write(b []byte) (int, error) {
	grw.decide()
	if grw.passthrough {
		return grw.ResponseWriter.Write(b)
	}
	return grw.gz.Write(b)
}

func (grw *gzipResponseWriter) Flush() {
	if grw.compressing() {
		grw.gz.Flush()
	}
	if f, ok := grw.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (grw *gzipResponseWriter) Unwrap() http.ResponseWriter {
	return grw.ResponseWriter
}

var gzipWriterPool = sync.Pool{
	New: func() any {
		w, _ := gzip.NewWriterLevel(nil, gzip.DefaultCompression)
		return w
	},
}

// gzipCompression adds gzip compression to HTTP responses when the client
// supports it (Accept-Encoding: gzip). This reduces response size and can
// help security software by making the HTTP body harder to match against
// malware signatures. SSE and WebSocket endpoints are excluded.
func gzipCompression(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Skip compression for WebSocket and SSE connections.
		if isUpgradeRequest(r) || isSSEAccept(r) {
			next.ServeHTTP(w, r)
			return
		}

		// Skip if client doesn't accept gzip.
		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			next.ServeHTTP(w, r)
			return
		}

		gz := gzipWriterPool.Get().(*gzip.Writer)
		gz.Reset(w)
		grw := &gzipResponseWriter{ResponseWriter: w, gz: gz}
		defer func() {
			if grw.compressing() {
				gz.Close()
			}
			gzipWriterPool.Put(gz)
		}()

		next.ServeHTTP(grw, r)
	})
}

func isUpgradeRequest(r *http.Request) bool {
	for _, v := range r.Header["Upgrade"] {
		if strings.EqualFold(v, "websocket") {
			return true
		}
	}
	return false
}

func isSSEAccept(r *http.Request) bool {
	accept := r.Header.Get("Accept")
	return strings.Contains(accept, "text/event-stream")
}
