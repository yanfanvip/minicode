package docindex

// SectionSource is one extracted document section used for note sync.
type SectionSource struct {
	PageNum      int
	SectionTitle string
	HeadingLevel int
	Text         string
}

// MergeSectionEntries combines freshly extracted sections with indexed page metadata.
// Extracted sections are authoritative for page count and body text.
func MergeSectionEntries(sections []SectionSource, entries []*PageEntry) []*PageEntry {
	if len(sections) == 0 {
		return entries
	}
	byPage := make(map[int]*PageEntry, len(entries))
	for _, e := range entries {
		byPage[e.PageNum] = e
	}
	out := make([]*PageEntry, 0, len(sections))
	for _, sec := range sections {
		e := byPage[sec.PageNum]
		if e == nil {
			e = &PageEntry{
				PageNum:      sec.PageNum,
				SectionTitle: sec.SectionTitle,
				HeadingLevel: sec.HeadingLevel,
			}
		} else {
			if sec.SectionTitle != "" {
				e.SectionTitle = sec.SectionTitle
			}
			if sec.HeadingLevel > 0 {
				e.HeadingLevel = sec.HeadingLevel
			}
		}
		out = append(out, e)
	}
	return out
}
