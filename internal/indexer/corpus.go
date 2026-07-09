package indexer

import (
	"strings"
	"sync"
	"unicode"
)

// PageText holds the raw extracted text for a single indexed page/section.
type PageText struct {
	PageNum      int
	Text         string
	SectionTitle string
	HeadingLevel int
}

// PageCorpus holds the deduplicated keyword corpus for a single page.
type PageCorpus struct {
	PageNum  int
	Keywords []string
}

// BuildCorpora converts page texts to keyword corpora in parallel.
// Each corpus is deduplicated, lowercased, and stripped of stop words and
// non-alphabetic tokens.
func BuildCorpora(pages []PageText) []PageCorpus {
	corpora := make([]PageCorpus, len(pages))

	var wg sync.WaitGroup
	for i, pt := range pages {
		wg.Add(1)
		go func(idx int, p PageText) {
			defer wg.Done()
			corpora[idx] = PageCorpus{
				PageNum:  p.PageNum,
				Keywords: extractKeywords(p.Text),
			}
		}(i, pt)
	}
	wg.Wait()

	return corpora
}

// extractKeywords splits text into tokens, expands camelCase identifiers,
// removes stop words and short tokens, and deduplicates the result.
func extractKeywords(text string) []string {
	seen := make(map[string]struct{})
	var keywords []string

	for _, token := range strings.FieldsFunc(text, func(r rune) bool {
		return !unicode.IsLetter(r)
	}) {
		for _, word := range splitCamelCase(token) {
			if len(word) < 2 {
				continue
			}
			if isStopWord(word) {
				continue
			}
			if _, dup := seen[word]; dup {
				continue
			}
			seen[word] = struct{}{}
			keywords = append(keywords, word)
		}
	}

	return keywords
}

// splitCamelCase splits a camelCase or PascalCase token into lowercase parts.
func splitCamelCase(word string) []string {
	runes := []rune(word)
	if len(runes) == 0 {
		return nil
	}
	var parts []string
	start := 0
	for i := 1; i < len(runes); i++ {
		if unicode.IsUpper(runes[i]) {
			parts = append(parts, strings.ToLower(string(runes[start:i])))
			start = i
		}
	}
	parts = append(parts, strings.ToLower(string(runes[start:])))
	return parts
}
