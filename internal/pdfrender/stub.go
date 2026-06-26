package pdfrender

import (
	"fmt"
	"image"
)

func available() bool { return false }

func renderPageImage(_ string, _ int) ([]byte, string, error) {
	return nil, "", fmt.Errorf("pdf page rendering is disabled in this build")
}

type stubDocument struct{}

func (stubDocument) NumPage() int { return 0 }
func (stubDocument) ImageDPI(int, float64) (image.Image, error) {
	return nil, fmt.Errorf("pdf rendering unavailable")
}
func (stubDocument) Close() {}

func openDocument(_ string) (Document, error) {
	return nil, fmt.Errorf("pdf page rendering is disabled in this build")
}
