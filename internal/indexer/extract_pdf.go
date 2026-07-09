package indexer

import (
	"fmt"
	"strings"

	"github.com/ledongthuc/pdf"
)

func extractPDF(filePath string) ([]PageText, error) {
	f, r, err := pdf.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("open pdf %s: %w", filePath, err)
	}
	defer f.Close()

	total := r.NumPage()
	if total == 0 {
		return nil, fmt.Errorf("pdf %s has no pages", filePath)
	}

	var pages []PageText
	for i := 1; i <= total; i++ {
		page := r.Page(i)
		if page.V.IsNull() {
			continue
		}
		text, err := page.GetPlainText(nil)
		if err != nil {
			return nil, fmt.Errorf("extract pdf page %d from %s: %w", i, filePath, err)
		}
		text = strings.TrimSpace(text)
		if text == "" {
			continue
		}
		pages = append(pages, PageText{
			PageNum: i,
			Text:    text,
		})
	}
	if len(pages) == 0 {
		return nil, fmt.Errorf("no text extracted from pdf %s", filePath)
	}
	return pages, nil
}
