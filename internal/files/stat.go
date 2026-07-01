package files

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"unicode"
)

// Stat describes file metadata for polling and pre-preview checks.
type Stat struct {
	Path         string `json:"path"`
	Size         int64  `json:"size"`
	ModTime      int64  `json:"modTime"`
	Binary       bool   `json:"binary"`
	NeedsConfirm bool   `json:"needsConfirm"`
	TooLarge     bool   `json:"tooLarge"`
}

// StatFile returns lightweight metadata without reading the full file.
func StatFile(workspaceRoot, relPath string) (*Stat, error) {
	absPath, rel, err := ResolveWorkspacePath(workspaceRoot, relPath)
	if err != nil {
		return nil, err
	}

	info, err := os.Stat(absPath)
	if err != nil {
		return nil, fmt.Errorf("stat: %w", err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("%s is a directory", rel)
	}

	size := info.Size()
	result := &Stat{
		Path:         rel,
		Size:         size,
		ModTime:      info.ModTime().UnixMilli(),
		NeedsConfirm: size > ConfirmPreviewBytes && size <= MaxReadBytes,
		TooLarge:     size > MaxReadBytes,
	}

	if size > 0 {
		binary, err := detectBinaryFile(absPath)
		if err != nil {
			return nil, err
		}
		result.Binary = binary
		if result.Binary {
			result.NeedsConfirm = false
		}
	}
	return result, nil
}

// detectBinaryFile reads up to 8 KiB from the file start to detect binary content.
func detectBinaryFile(absPath string) (bool, error) {
	f, err := os.Open(absPath)
	if err != nil {
		return false, fmt.Errorf("open file: %w", err)
	}
	defer f.Close()

	buf := make([]byte, 8192)
	n, err := io.ReadFull(f, buf)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return false, fmt.Errorf("read sample: %w", err)
	}
	return isBinaryContent(buf[:n]), nil
}

func isBinaryContent(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	sample := data
	if len(sample) > 8192 {
		sample = sample[:8192]
	}
	if bytes.Contains(sample, []byte{0}) {
		return true
	}
	nonPrintable := 0
	for _, b := range sample {
		if b == '\n' || b == '\r' || b == '\t' {
			continue
		}
		if b < 32 || b > 126 {
			if !unicode.IsPrint(rune(b)) {
				nonPrintable++
			}
		}
	}
	return float64(nonPrintable)/float64(len(sample)) > 0.3
}
