package server

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

const appScript = "export const hello = () => 'hello';\n// padding to make gzip worthwhile\n"

func gzipBytes(t *testing.T, b []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(b); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func gunzipBytes(t *testing.T, b []byte) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("body is not gzip: %v", err)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// newTestStaticServer builds a staticServer over a dist tree shaped like a real
// build: compressible assets present only as .gz, index.html left plain.
func newTestStaticServer(t *testing.T) *staticServer {
	t.Helper()
	sub := fstest.MapFS{
		"assets/app.js": &fstest.MapFile{Data: gzipBytes(t, []byte(appScript))},
		"favicon.svg":   &fstest.MapFile{Data: []byte(`<svg/>`)},
		"index.html":    &fstest.MapFile{Data: []byte("<!DOCTYPE html><html></html>")},
	}
	// The build writes assets/app.js.gz; MapFS keys cannot be renamed in place.
	sub["assets/app.js.gz"] = sub["assets/app.js"]
	delete(sub, "assets/app.js")

	return &staticServer{
		sub:        sub,
		indexHTML:  []byte("<!DOCTYPE html><html></html>"),
		fileServer: http.FileServer(http.FS(sub)),
	}
}

func TestServeAsset_PrecompressedPassthrough(t *testing.T) {
	ss := newTestStaticServer(t)
	req := httptest.NewRequest(http.MethodGet, "/assets/app.js", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()

	ss.serveAsset(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", got)
	}
	if got := rec.Header().Get("Content-Type"); got != "text/javascript; charset=utf-8" {
		t.Fatalf("Content-Type = %q, want text/javascript", got)
	}
	if got := rec.Header().Get("Vary"); got != "Accept-Encoding" {
		t.Fatalf("Vary = %q, want Accept-Encoding", got)
	}
	if got := string(gunzipBytes(t, rec.Body.Bytes())); got != appScript {
		t.Fatalf("decoded body = %q, want %q", got, appScript)
	}
}

func TestServeAsset_DecompressesForClientWithoutGzip(t *testing.T) {
	ss := newTestStaticServer(t)
	req := httptest.NewRequest(http.MethodGet, "/assets/app.js", nil)
	rec := httptest.NewRecorder()

	ss.serveAsset(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Content-Encoding"); got != "" {
		t.Fatalf("Content-Encoding = %q, want empty", got)
	}
	if got := rec.Body.String(); got != appScript {
		t.Fatalf("body = %q, want %q", got, appScript)
	}
}

func TestServeAsset_PlainFileStillServed(t *testing.T) {
	ss := newTestStaticServer(t)
	req := httptest.NewRequest(http.MethodGet, "/favicon.svg", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()

	ss.serveAsset(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Content-Encoding"); got != "" {
		t.Fatalf("Content-Encoding = %q, want empty for an uncompressed file", got)
	}
	if got := rec.Body.String(); got != `<svg/>` {
		t.Fatalf("body = %q", got)
	}
}

func TestServeAsset_MissingFileIs404(t *testing.T) {
	ss := newTestStaticServer(t)
	req := httptest.NewRequest(http.MethodGet, "/assets/nope.js", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()

	ss.serveAsset(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

// A pre-encoded body must reach the client encoded exactly once. Compressing it
// again would leave every asset unreadable.
func TestGzipCompression_DoesNotRecompressPreEncodedBody(t *testing.T) {
	ss := newTestStaticServer(t)
	h := gzipCompression(http.HandlerFunc(ss.serveAsset))

	req := httptest.NewRequest(http.MethodGet, "/assets/app.js", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, req)

	if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", got)
	}
	if got := string(gunzipBytes(t, rec.Body.Bytes())); got != appScript {
		t.Fatalf("one gunzip should yield the source, got %q", got)
	}
}

func TestGzipCompression_StillCompressesPlainHandler(t *testing.T) {
	const body = "a plain response long enough that compressing it is meaningful\n"
	h := gzipCompression(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(body))
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/anything", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, req)

	if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", got)
	}
	if got := string(gunzipBytes(t, rec.Body.Bytes())); got != body {
		t.Fatalf("decoded body = %q, want %q", got, body)
	}
}

func TestGzipCompression_SkipsClientWithoutGzip(t *testing.T) {
	const body = "uncompressed please"
	h := gzipCompression(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body))
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/anything", nil)
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, req)

	if got := rec.Header().Get("Content-Encoding"); got != "" {
		t.Fatalf("Content-Encoding = %q, want empty", got)
	}
	if got := rec.Body.String(); got != body {
		t.Fatalf("body = %q, want %q", got, body)
	}
}

func TestAcceptsGzip(t *testing.T) {
	cases := []struct {
		header string
		want   bool
	}{
		{"", false},
		{"gzip", true},
		{"GZIP", true},
		{"deflate, gzip;q=0.8", true},
		{"br, deflate", false},
		{"gzipped", false},
	}
	for _, c := range cases {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		if c.header != "" {
			req.Header.Set("Accept-Encoding", c.header)
		}
		if got := acceptsGzip(req); got != c.want {
			t.Errorf("acceptsGzip(%q) = %v, want %v", c.header, got, c.want)
		}
	}
}

func TestGzipCompression_SkipsAlreadyCompressedFormats(t *testing.T) {
	font := []byte("wOF2 pretend this is a font file body")
	h := gzipCompression(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "font/woff2")
		_, _ = w.Write(font)
	}))

	req := httptest.NewRequest(http.MethodGet, "/vendor/font.woff2", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, req)

	if got := rec.Header().Get("Content-Encoding"); got != "" {
		t.Fatalf("Content-Encoding = %q, want empty for woff2", got)
	}
	if !bytes.Equal(rec.Body.Bytes(), font) {
		t.Fatalf("body was altered: %q", rec.Body.String())
	}
}

func TestIsOpaqueContentType(t *testing.T) {
	cases := map[string]bool{
		"":                               false,
		"text/javascript; charset=utf-8": false,
		"application/json":               false,
		"application/wasm":               false,
		"image/svg+xml":                  false,
		"font/woff2":                     true,
		"FONT/WOFF2":                     true,
		"image/png":                      true,
		"video/mp4":                      true,
		"audio/mpeg":                     true,
	}
	for ctype, want := range cases {
		if got := isOpaqueContentType(ctype); got != want {
			t.Errorf("isOpaqueContentType(%q) = %v, want %v", ctype, got, want)
		}
	}
}
