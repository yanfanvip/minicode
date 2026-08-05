package indexer

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
)

// extractSchemaVersion participates in every content hash. Bump it whenever the
// extraction or splitting rules change, so already-indexed documents are treated
// as stale and rebuilt even though their bytes never moved.
const extractSchemaVersion = "1"

// FileContentHash fingerprints a document's bytes for staleness detection.
// Content, not mtime: a checkout or a touch must not force a re-index, and an
// edit that preserves the section count must not be able to hide from one.
func FileContentHash(filePath string) (string, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return "", fmt.Errorf("open %s: %w", filePath, err)
	}
	defer f.Close()

	h := sha256.New()
	fmt.Fprintf(h, "v%s\x00", extractSchemaVersion)
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("hash %s: %w", filePath, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
