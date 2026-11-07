package indexer

import (
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const (
	autoIndexMaxLabels     = 8
	autoIndexMaxKeywords   = 5
	autoIndexMinLabelRunes = 2
)

// CanAutoIndexBySection reports whether a document can be labeled from its own
// heading structure without calling the IndexAgent LLM.
func CanAutoIndexBySection(ext string, pages []PageText) bool {
	if !hasHeadingStructure(ext) {
		return false
	}
	if len(pages) == 0 {
		return false
	}
	for _, p := range pages {
		if strings.TrimSpace(p.SectionTitle) != "" {
			return true
		}
	}
	return len(pages) > 1
}

// hasHeadingStructure reports formats whose extractor splits into titled sections.
func hasHeadingStructure(ext string) bool {
	switch strings.ToLower(ext) {
	case ".md", ".mdc", ".rst":
		return true
	default:
		return false
	}
}

// AutoSectionLabels builds descriptive knowledge-point labels for one section.
func AutoSectionLabels(page PageText, corpus PageCorpus, docBaseName string) []string {
	seen := make(map[string]struct{})
	var labels []string

	add := func(label string) {
		label = strings.TrimSpace(label)
		if utf8.RuneCountInString(label) < autoIndexMinLabelRunes {
			return
		}
		key := strings.ToLower(label)
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		labels = append(labels, label)
	}

	title := strings.TrimSpace(page.SectionTitle)
	if title != "" {
		add(title)
		for _, part := range splitTitleParts(title) {
			add(part)
		}
	} else {
		name := strings.TrimSuffix(docBaseName, filepath.Ext(docBaseName))
		add(name)
	}

	for i, kw := range corpus.Keywords {
		if i >= autoIndexMaxKeywords || len(labels) >= autoIndexMaxLabels {
			break
		}
		add(kw)
	}

	if len(labels) == 0 && len(corpus.Keywords) > 0 {
		for i, kw := range corpus.Keywords {
			if i >= autoIndexMaxKeywords {
				break
			}
			add(kw)
		}
	}
	return labels
}

func splitTitleParts(title string) []string {
	replacer := strings.NewReplacer("·", "|", "—", "|", "–", "|", ":", "|", "：", "|", "、", "|")
	normalized := replacer.Replace(title)
	var parts []string
	for _, chunk := range strings.Split(normalized, "|") {
		chunk = strings.TrimSpace(chunk)
		if chunk == "" {
			continue
		}
		for _, piece := range strings.FieldsFunc(chunk, func(r rune) bool {
			return r == '-' || r == '/'
		}) {
			piece = strings.TrimSpace(piece)
			if piece != "" {
				parts = append(parts, piece)
			}
		}
	}
	return parts
}

func corpusForPage(corpora []PageCorpus, pageNum int) PageCorpus {
	for _, c := range corpora {
		if c.PageNum == pageNum {
			return c
		}
	}
	return PageCorpus{PageNum: pageNum}
}
