package docindex

// PageEntry represents a single indexed page in a document.
type PageEntry struct {
	ID           string   `json:"id"`
	DocPath      string   `json:"docPath"`
	PageNum      int      `json:"pageNum"`
	SectionTitle string   `json:"sectionTitle,omitempty"`
	HeadingLevel int      `json:"headingLevel,omitempty"`
	Keywords     []string `json:"keywords"`
	Labels       []string `json:"labels"`
	Summary      string   `json:"summary,omitempty"`
	// ContentHash fingerprints the source file this page was extracted from,
	// so a re-index can tell an unchanged document from an edited one.
	ContentHash string `json:"contentHash,omitempty"`
	// SourceMtime/SourceSize record the file's mtime (unix millis) and byte
	// size when ContentHash was computed, letting a later run skip re-hashing
	// a file that stat's out unchanged.
	SourceMtime int64  `json:"-"`
	SourceSize  int64  `json:"-"`
	Embedding   []byte `json:"-"`
	IndexedAt   int64  `json:"indexedAt"`
}

// SearchResult is one semantic search hit for API responses.
type SearchResult struct {
	DocPath      string   `json:"docPath"`
	PageNum      int      `json:"pageNum"`
	SectionTitle string   `json:"sectionTitle,omitempty"`
	Labels       []string `json:"labels"`
	Summary      string   `json:"summary,omitempty"`
	Score        float64  `json:"score"`
	IndexedAt    int64    `json:"indexedAt"`
}

// PageDetail is the API view of an indexed page (embedding blob omitted).
type PageDetail struct {
	PageNum      int      `json:"pageNum"`
	SectionTitle string   `json:"sectionTitle,omitempty"`
	HeadingLevel int      `json:"headingLevel,omitempty"`
	Labels       []string `json:"labels"`
	Summary      string   `json:"summary,omitempty"`
	HasEmbedding bool     `json:"hasEmbedding"`
	IndexedAt    int64    `json:"indexedAt"`
}

// DocSummary holds a document's metadata for the UI listing.
type DocSummary struct {
	DocPath      string        `json:"docPath"`
	PageCount    int           `json:"pageCount"`
	SectionCount int           `json:"sectionCount,omitempty"`
	Pages        []*PageDetail `json:"pages,omitempty"`
	Labels       []string      `json:"labels,omitempty"`
	LabelCount   int           `json:"labelCount,omitempty"`
	HasEmbedding bool          `json:"hasEmbedding,omitempty"`
	Summary      string        `json:"summary,omitempty"`
	IndexedAt    int64         `json:"indexedAt"`
}
