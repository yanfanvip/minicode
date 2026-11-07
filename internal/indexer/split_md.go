package indexer

import (
	"regexp"
	"strings"
)

var (
	markdownHeadingRe = regexp.MustCompile(`^(\s{0,3})(#{1,6})\s*(.+?)(?:\s+\{#.+?\})?\s*$`)
	setextHeadingRe   = regexp.MustCompile(`^(\s{0,3})(=+|-+)\s*$`)
)

type mdSection struct {
	Title string
	Level int
	Text  string
}

// SplitMarkdownByHeadings splits markdown content into sections at every ATX/setext heading.
// Each heading becomes its own section; nothing is merged away.
func SplitMarkdownByHeadings(content string) []PageText {
	content = strings.TrimSpace(content)
	if content == "" {
		return nil
	}

	content = stripYAMLFrontMatter(content)
	return sectionsToPages(splitMarkdownSections(content), content)
}

// sectionsToPages numbers extracted sections into indexable pages. A document
// with no detected headings stays a single page so it is still indexable.
func sectionsToPages(sections []mdSection, content string) []PageText {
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

func stripYAMLFrontMatter(content string) string {
	if !strings.HasPrefix(content, "---") {
		return content
	}
	lines := strings.Split(content, "\n")
	if len(lines) < 3 {
		return content
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			return strings.TrimSpace(strings.Join(lines[i+1:], "\n"))
		}
	}
	return content
}

func splitMarkdownSections(content string) []mdSection {
	lines := strings.Split(content, "\n")
	var sections []mdSection
	var current *mdSection
	var preamble strings.Builder
	inCodeFence := false

	flushCurrent := func() {
		if current == nil {
			return
		}
		current.Text = strings.TrimSpace(current.Text)
		if current.Text == "" && current.Title != "" {
			level := current.Level
			if level <= 0 {
				level = 1
			}
			current.Text = strings.Repeat("#", level) + " " + current.Title
		}
		if current.Text != "" {
			sections = append(sections, *current)
		}
		current = nil
	}

	appendLine := func(line string) {
		if current != nil {
			if current.Text != "" {
				current.Text += "\n"
			}
			current.Text += line
			return
		}
		if preamble.Len() > 0 {
			preamble.WriteByte('\n')
		}
		preamble.WriteString(line)
	}

	for i := 0; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			if !inCodeFence {
				inCodeFence = true
			} else {
				inCodeFence = false
			}
			appendLine(line)
			continue
		}
		if inCodeFence {
			appendLine(line)
			continue
		}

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
				Title: strings.TrimSpace(m[3]),
				Level: len(m[2]),
				Text:  strings.TrimSpace(m[2] + " " + m[3]),
			}
			continue
		}

		if current == nil && trimmed != "" && i+1 < len(lines) {
			if underline := setextHeadingRe.FindStringSubmatch(lines[i+1]); underline != nil {
				level := 2
				if strings.HasPrefix(underline[2], "=") {
					level = 1
				}
				flushCurrent()
				if preamble.Len() > 0 {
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
				title := strings.TrimSpace(line)
				current = &mdSection{
					Title: title,
					Level: level,
					Text:  title,
				}
				i++
				continue
			}
		}

		appendLine(line)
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

// PageTextByNumber finds extracted page text by page number.
func PageTextByNumber(pages []PageText, pageNum int) (PageText, bool) {
	for _, p := range pages {
		if p.PageNum == pageNum {
			return p, true
		}
	}
	return PageText{}, false
}
