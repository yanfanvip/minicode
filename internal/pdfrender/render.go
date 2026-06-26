package pdfrender

import "image"

// Render tuning. The long edge is capped well under common vision-model limits
// (Anthropic resizes images above ~1568px), and DPI is clamped so tiny pages
// aren't upscaled into huge images nor large pages rendered illegibly small.
const (
	MaxLongEdgePx  = 1400.0
	MaxDPI         = 150.0
	MinDPI         = 50.0
	JPEGQuality    = 80
	LatexJPEGQuality = 85
)

// Available reports whether PDF page rendering is compiled in.
func Available() bool {
	return available()
}

// RenderPageImage renders a single PDF page (1-based) to a JPEG image.
func RenderPageImage(path string, page int) ([]byte, string, error) {
	return renderPageImage(path, page)
}

// Document supports multi-page PDF rendering.
type Document interface {
	NumPage() int
	ImageDPI(page int, dpi float64) (image.Image, error)
	Close()
}

// Open opens a PDF file for rendering. Returns an error when MuPDF is unavailable.
func Open(path string) (Document, error) {
	return openDocument(path)
}
