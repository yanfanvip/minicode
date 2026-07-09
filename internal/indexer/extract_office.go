package indexer

import (
	"archive/zip"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var xmlTagRe = regexp.MustCompile(`<[^>]+>`)
var xmlEntityRe = regexp.MustCompile(`&(?:amp|lt|gt|quot|apos|#(\d+)|#x([0-9a-fA-F]+));`)

func xmlToPlain(xml string) string {
	xml = xmlEntityRe.ReplaceAllStringFunc(xml, decodeXMLEntity)
	text := xmlTagRe.ReplaceAllString(xml, " ")
	return collapseWhitespace(text)
}

func decodeXMLEntity(s string) string {
	switch s {
	case "&amp;":
		return "&"
	case "&lt;":
		return "<"
	case "&gt;":
		return ">"
	case "&quot;":
		return `"`
	case "&apos;":
		return "'"
	}
	if strings.HasPrefix(s, "&#x") {
		if v, err := strconv.ParseInt(s[3:len(s)-1], 16, 32); err == nil {
			return string(rune(v))
		}
	}
	if strings.HasPrefix(s, "&#") {
		if v, err := strconv.ParseInt(s[2:len(s)-1], 10, 32); err == nil {
			return string(rune(v))
		}
	}
	return s
}

func collapseWhitespace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func readZipEntryText(r *zip.ReadCloser, name string) (string, error) {
	for _, f := range r.File {
		if f.Name != name {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return "", err
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return "", err
		}
		return string(data), nil
	}
	return "", fmt.Errorf("%s not found in archive", name)
}

func listZipEntries(r *zip.ReadCloser, prefix string) []string {
	var names []string
	for _, f := range r.File {
		if strings.HasPrefix(f.Name, prefix) {
			names = append(names, f.Name)
		}
	}
	sort.Strings(names)
	return names
}

func extractDOCX(filePath string) ([]PageText, error) {
	r, err := zip.OpenReader(filePath)
	if err != nil {
		return nil, fmt.Errorf("open docx %s: %w", filePath, err)
	}
	defer r.Close()

	xml, err := readZipEntryText(r, "word/document.xml")
	if err != nil {
		return nil, err
	}
	text := xmlToPlain(xml)
	if strings.TrimSpace(text) == "" {
		return nil, fmt.Errorf("no text extracted from docx %s", filePath)
	}
	return []PageText{{PageNum: 1, Text: text}}, nil
}

func extractPPTX(filePath string) ([]PageText, error) {
	r, err := zip.OpenReader(filePath)
	if err != nil {
		return nil, fmt.Errorf("open pptx %s: %w", filePath, err)
	}
	defer r.Close()

	slides := listZipEntries(r, "ppt/slides/slide")
	if len(slides) == 0 {
		return nil, fmt.Errorf("no slides found in pptx %s", filePath)
	}

	sort.Slice(slides, func(i, j int) bool {
		return slideNum(slides[i]) < slideNum(slides[j])
	})

	var pages []PageText
	for i, name := range slides {
		xml, err := readZipEntryText(r, name)
		if err != nil {
			return nil, err
		}
		text := xmlToPlain(xml)
		if strings.TrimSpace(text) == "" {
			continue
		}
		pages = append(pages, PageText{
			PageNum: i + 1,
			Text:    text,
		})
	}
	if len(pages) == 0 {
		return nil, fmt.Errorf("no text extracted from pptx %s", filePath)
	}
	return pages, nil
}

func slideNum(path string) int {
	base := strings.TrimSuffix(filepath.Base(path), ".xml")
	base = strings.TrimPrefix(base, "slide")
	n, _ := strconv.Atoi(base)
	return n
}

func extractXLSX(filePath string) ([]PageText, error) {
	r, err := zip.OpenReader(filePath)
	if err != nil {
		return nil, fmt.Errorf("open xlsx %s: %w", filePath, err)
	}
	defer r.Close()

	xml, err := readZipEntryText(r, "xl/sharedStrings.xml")
	if err != nil {
		return nil, err
	}
	text := xmlToPlain(xml)
	if strings.TrimSpace(text) == "" {
		return nil, fmt.Errorf("no text extracted from xlsx %s", filePath)
	}
	return []PageText{{PageNum: 1, Text: text}}, nil
}

func unsupportedLegacyOffice(ext string) error {
	return fmt.Errorf("legacy %s format is not supported; convert to Open XML (.docx/.pptx/.xlsx)", ext)
}
