package indexer

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	minSectionRunes   = 80
	maxSectionsPerDoc = 64
)

var markdownHeadingRe = regexp.MustCompile(`^(#{1,6})\s+(.+?)\s*$`)

type mdSection struct {
	Title string
	Level int
	Text  string
}

// SplitMarkdownByHeadings splits markdown content into sections at heading boundaries.
// Small adjacent sections are merged; documents without headings remain a single page.
func SplitMarkdownByHeadings(content string) []PageText {
	content = strings.TrimSpace(content)
	if content == "" {
		return nil
	}

	sections := splitMarkdownSections(content)
	if len(sections) == 0 {
		return []PageText{{PageNum: 1, Text: content}}
	}
	if len(sections) == 1 && sections[0].Level == 0 {
		return []PageText{{
			PageNum:      1,
			Text:         sections[0].Text,
			SectionTitle: sections[0].Title,
			HeadingLevel: sections[0].Level,
		}}
	}

	sections = mergeSmallMarkdownSections(sections, minSectionRunes)
	if len(sections) > maxSectionsPerDoc {
		sections = sections[:maxSectionsPerDoc]
	}

	pages := make([]PageText, len(sections))
	for i, sec := range sections {
		pages[i] = PageText{
			PageNum:      i + 1,
			Text:         sec.Text,
			SectionTitle: sec.Title,
			HeadingLevel: sec.Level,
		}
	}
	return pages
}

func splitMarkdownSections(content string) []mdSection {
	lines := strings.Split(content, "\n")
	var sections []mdSection
	var current *mdSection
	var preamble strings.Builder

	flushCurrent := func() {
		if current == nil {
			return
		}
		current.Text = strings.TrimSpace(current.Text)
		if current.Text != "" {
			sections = append(sections, *current)
		}
		current = nil
	}

	for _, line := range lines {
		if m := markdownHeadingRe.FindStringSubmatch(line); m != nil {
			flushCurrent()
			if current == nil && preamble.Len() > 0 {
				text := strings.TrimSpace(preamble.String())
				if text != "" {
					sections = append(sections, mdSection{
						Title: "文档前言",
						Level: 0,
						Text:  text,
					})
				}
				preamble.Reset()
			}
			current = &mdSection{
				Title: strings.TrimSpace(m[2]),
				Level: len(m[1]),
				Text:  line,
			}
			continue
		}
		if current != nil {
			if current.Text != "" {
				current.Text += "\n"
			}
			current.Text += line
		} else {
			if preamble.Len() > 0 {
				preamble.WriteByte('\n')
			}
			preamble.WriteString(line)
		}
	}

	if current != nil {
		flushCurrent()
	} else if preamble.Len() > 0 {
		text := strings.TrimSpace(preamble.String())
		if text != "" {
			sections = append(sections, mdSection{Title: "", Level: 0, Text: text})
		}
	}
	return sections
}

func mergeSmallMarkdownSections(sections []mdSection, minRunes int) []mdSection {
	if len(sections) <= 1 || minRunes <= 0 {
		return sections
	}
	out := make([]mdSection, 0, len(sections))
	for _, sec := range sections {
		if sec.Level > 0 {
			out = append(out, sec)
			continue
		}
		if len(out) == 0 {
			out = append(out, sec)
			continue
		}
		if utf8.RuneCountInString(sec.Text) >= minRunes {
			out = append(out, sec)
			continue
		}
		last := &out[len(out)-1]
		if last.Text != "" {
			last.Text += "\n\n"
		}
		if sec.Title != "" {
			last.Text += "## " + sec.Title + "\n\n"
		}
		last.Text += sec.Text
		if last.Title == "" && sec.Title != "" {
			last.Title = sec.Title
		}
	}
	return out
}

// PageTextByNumber finds extracted page text by page number.
func PageTextByNumber(pages []PageText, pageNum int) (PageText, bool) {
	for _, p := range pages {
		if p.PageNum == pageNum {
			return p, true
		}
	}
	return PageText{}, false
}
