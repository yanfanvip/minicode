package indexer

import (
	"strings"
	"unicode/utf8"
)

// rstAdornmentChars are the punctuation characters reStructuredText accepts as
// section underlines and overlines.
const rstAdornmentChars = "!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~"

// minRSTAdornment is the shortest run treated as an adornment. Two characters is
// legal reStructuredText, but ".." (a comment marker) and "--" appear often
// enough in prose that requiring three trades a rare miss for far fewer
// false sections.
const minRSTAdornment = 3

// SplitRSTByHeadings splits reStructuredText into sections at every underlined
// or overlined title. Heading levels follow RST's rule that the hierarchy is
// established by the order adornment styles first appear in the document.
func SplitRSTByHeadings(content string) []PageText {
	content = strings.TrimSpace(content)
	if content == "" {
		return nil
	}
	return sectionsToPages(splitRSTSections(content), content)
}

// rstAdornment reports the punctuation character a line is built from, when the
// whole line is one run of a single adornment character.
func rstAdornment(line string) (byte, bool) {
	trimmed := strings.TrimRight(line, " \t\r")
	if len(trimmed) < minRSTAdornment {
		return 0, false
	}
	c := trimmed[0]
	if !strings.ContainsRune(rstAdornmentChars, rune(c)) {
		return 0, false
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] != c {
			return 0, false
		}
	}
	return c, true
}

func adornmentWidth(line string) int {
	return len(strings.TrimRight(line, " \t\r"))
}

func splitRSTSections(content string) []mdSection {
	lines := strings.Split(content, "\n")
	var sections []mdSection
	var current *mdSection
	var preamble strings.Builder

	// RST has no fixed heading depths: the first style seen is level 1, the next
	// distinct style level 2, and so on.
	levels := make(map[string]int)
	levelFor := func(style string) int {
		if l, ok := levels[style]; ok {
			return l
		}
		l := len(levels) + 1
		levels[style] = l
		return l
	}

	flushCurrent := func() {
		if current == nil {
			return
		}
		current.Text = strings.TrimSpace(current.Text)
		if current.Text == "" && current.Title != "" {
			current.Text = current.Title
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

	startSection := func(title string, level int, raw []string) {
		flushCurrent()
		if preamble.Len() > 0 {
			if text := strings.TrimSpace(preamble.String()); text != "" {
				sections = append(sections, mdSection{Title: "文档前言", Level: 0, Text: text})
			}
			preamble.Reset()
		}
		current = &mdSection{
			Title: title,
			Level: level,
			Text:  strings.TrimSpace(strings.Join(raw, "\n")),
		}
	}

	for i := 0; i < len(lines); i++ {
		// Overline form: adornment / title / matching adornment.
		if over, ok := rstAdornment(lines[i]); ok && i+2 < len(lines) {
			title := strings.TrimSpace(lines[i+1])
			under, underOK := rstAdornment(lines[i+2])
			if underOK && under == over && title != "" {
				if _, titleIsRule := rstAdornment(lines[i+1]); !titleIsRule {
					startSection(title, levelFor("over"+string(over)),
						[]string{lines[i], lines[i+1], lines[i+2]})
					i += 2
					continue
				}
			}
		}

		// Underline form: title / adornment at least as wide as the title.
		// The non-blank title line is what separates this from a transition,
		// which RST writes as a lone adornment run between blank lines.
		title := strings.TrimSpace(lines[i])
		if title != "" && i+1 < len(lines) {
			if _, titleIsRule := rstAdornment(lines[i]); !titleIsRule {
				if _, ok := rstAdornment(lines[i+1]); ok {
					under, _ := rstAdornment(lines[i+1])
					if adornmentWidth(lines[i+1]) >= utf8.RuneCountInString(title) {
						startSection(title, levelFor("under"+string(under)),
							[]string{lines[i], lines[i+1]})
						i++
						continue
					}
				}
			}
		}

		appendLine(lines[i])
	}

	flushCurrent()
	if preamble.Len() > 0 {
		if text := strings.TrimSpace(preamble.String()); text != "" {
			sections = append(sections, mdSection{Title: "", Level: 0, Text: text})
		}
	}
	return sections
}
