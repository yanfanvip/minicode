package files

const (
	// ConfirmPreviewBytes requires user confirmation before previewing larger files.
	ConfirmPreviewBytes = 1 * 1024 * 1024
	// MaxReadBytes is the maximum file size returned by ReadContent.
	MaxReadBytes = 5 * 1024 * 1024
	// DefaultLineLimit is the default number of lines returned per request.
	DefaultLineLimit = 200
)

// Entry is a single file or directory in a listing.
type Entry struct {
	Name       string `json:"name"`
	Path       string `json:"path"`
	IsDir      bool   `json:"isDir"`
	Size       int64  `json:"size,omitempty"`
	Expandable bool   `json:"expandable"`
}

// Content is a paginated file read result.
type Content struct {
	Path         string `json:"path"`
	Language     string `json:"language"`
	Content      string `json:"content"`
	TotalLines   int    `json:"totalLines"`
	Offset       int    `json:"offset"`
	Limit        int    `json:"limit"`
	Truncated    bool   `json:"truncated"`
	Binary       bool   `json:"binary"`
	Size         int64  `json:"size"`
	ModTime      int64  `json:"modTime"`
	TooLarge     bool   `json:"tooLarge,omitempty"`
	NeedsConfirm bool   `json:"needsConfirm,omitempty"`
}
