//go:build !windows || mupdf

package pdfrender

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"

	"github.com/gen2brain/go-fitz"
)

func available() bool { return true }

func renderPageImage(path string, page int) ([]byte, string, error) {
	doc, err := fitz.New(path)
	if err != nil {
		return nil, "", fmt.Errorf("open pdf for render: %w", err)
	}
	defer doc.Close()

	if page < 1 || page > doc.NumPage() {
		return nil, "", fmt.Errorf("page %d out of range (document has %d pages)", page, doc.NumPage())
	}
	idx := page - 1

	dpi := MaxDPI
	if b, err := doc.Bound(idx); err == nil {
		longPts := b.Dx()
		if b.Dy() > longPts {
			longPts = b.Dy()
		}
		if longPts > 0 {
			longInches := float64(longPts) / 72.0
			dpi = MaxLongEdgePx / longInches
			if dpi > MaxDPI {
				dpi = MaxDPI
			}
			if dpi < MinDPI {
				dpi = MinDPI
			}
		}
	}

	img, err := doc.ImageDPI(idx, dpi)
	if err != nil {
		return nil, "", fmt.Errorf("render page %d: %w", page, err)
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: JPEGQuality}); err != nil {
		return nil, "", fmt.Errorf("encode page %d to jpeg: %w", page, err)
	}
	return buf.Bytes(), "image/jpeg", nil
}

type fitzDocument struct {
	doc *fitz.Document
}

func openDocument(path string) (Document, error) {
	doc, err := fitz.New(path)
	if err != nil {
		return nil, err
	}
	return &fitzDocument{doc: doc}, nil
}

func (d *fitzDocument) NumPage() int {
	return d.doc.NumPage()
}

func (d *fitzDocument) ImageDPI(page int, dpi float64) (image.Image, error) {
	return d.doc.ImageDPI(page, dpi)
}

func (d *fitzDocument) Close() {
	d.doc.Close()
}
