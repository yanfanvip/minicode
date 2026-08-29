package docindex

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/provider/embedmodel"
)

// maxEmbedContentRunes limits section body text included in an embedding input.
// Path/title/labels are added separately and the final string is capped again
// by embedmodel.MaxInputRunes inside the local embedder.
const maxEmbedContentRunes = 1024

// Embedder computes vector embeddings for semantic search.
type Embedder interface {
	Embed(ctx context.Context, inputs []string) ([][]float32, error)
}

func floatsToBytes(f []float32) []byte {
	buf := make([]byte, len(f)*4)
	for i, v := range f {
		binary.LittleEndian.PutUint32(buf[i*4:], math.Float32bits(v))
	}
	return buf
}

// BytesToFloats decodes a little-endian float32 vector from bytes.
func BytesToFloats(b []byte) []float32 {
	if len(b)%4 != 0 {
		return nil
	}
	out := make([]float32, len(b)/4)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return out
}

func cosine(a, b []float32) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

// BuildEmbedText assembles the text that is embedded for a document page/section.
func BuildEmbedText(docPath, sectionTitle string, labels []string, contentPreview string) string {
	var b strings.Builder
	b.WriteString(filepath.ToSlash(docPath))
	if sectionTitle != "" {
		b.WriteString("\n")
		b.WriteString(sectionTitle)
	}
	if len(labels) > 0 {
		b.WriteString("\n")
		b.WriteString(strings.Join(labels, ", "))
	}
	preview := strings.TrimSpace(contentPreview)
	if preview != "" {
		b.WriteString("\n")
		b.WriteString(preview)
	}
	return b.String()
}

// BuildSectionSummary creates a markdown summary for one indexed section.
func BuildSectionSummary(relPath, sectionTitle string, labels []string, sectionText string) string {
	var b strings.Builder
	title := sectionTitle
	if title == "" {
		title = filepath.Base(relPath)
	}
	b.WriteString("## ")
	b.WriteString(title)
	b.WriteString("\n\n")
	b.WriteString("**路径:** `")
	b.WriteString(filepath.ToSlash(relPath))
	b.WriteString("`")
	if sectionTitle != "" {
		b.WriteString(" · **章节:** ")
		b.WriteString(sectionTitle)
	}
	b.WriteString("\n\n")
	if len(labels) > 0 {
		b.WriteString("**知识点:** ")
		b.WriteString(strings.Join(labels, " · "))
		b.WriteString("\n\n")
	}
			preview := strings.TrimSpace(sectionText)
	if preview != "" {
		runes := []rune(preview)
		if len(runes) > 1000 {
			preview = string(runes[:1000]) + "…"
		}
		b.WriteString(preview)
		b.WriteString("\n")
	}
	return b.String()
}

// BuildDocumentNoteContent combines all section summaries into one note.
func BuildDocumentNoteContent(relPath string, entries []*PageEntry) string {
	if len(entries) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("# ")
	b.WriteString(strings.TrimSuffix(filepath.Base(relPath), filepath.Ext(relPath)))
	b.WriteString("\n\n")
	b.WriteString("**路径:** `")
	b.WriteString(filepath.ToSlash(relPath))
	b.WriteString("`\n\n")
	for _, e := range entries {
		if e.Summary != "" {
			b.WriteString(e.Summary)
			b.WriteString("\n\n")
			continue
		}
		preview, _ := ReadContentPreview(e.DocPath)
		b.WriteString(BuildSectionSummary(relPath, e.SectionTitle, e.Labels, preview))
		b.WriteString("\n\n")
	}
	return strings.TrimSpace(b.String())
}

// ComputePageEmbedding returns the embedding vector and summary for one section.
func ComputePageEmbedding(ctx context.Context, embedder Embedder, entry *PageEntry, sectionText string) ([]float32, string, error) {
	if embedder == nil {
		return nil, "", fmt.Errorf("embedder unavailable")
	}
	if sectionText == "" {
		var err error
		sectionText, err = ReadContentPreview(entry.DocPath)
		if err != nil {
			return nil, "", err
		}
	}
	preview := sectionText
	runes := []rune(preview)
	if len(runes) > maxEmbedContentRunes {
		preview = string(runes[:maxEmbedContentRunes])
	}
	text := embedmodel.TruncateInput(BuildEmbedText(entry.DocPath, entry.SectionTitle, entry.Labels, preview))
	vecs, err := embedder.Embed(ctx, []string{text})
	if err != nil {
		return nil, "", err
	}
	if len(vecs) == 0 || len(vecs[0]) == 0 {
		return nil, "", fmt.Errorf("empty embedding vector")
	}
	rel, _ := filepath.Rel(filepath.Dir(entry.DocPath), entry.DocPath)
	if rel == "." {
		rel = filepath.Base(entry.DocPath)
	}
	return vecs[0], BuildSectionSummary(rel, entry.SectionTitle, entry.Labels, sectionText), nil
}

// ReadContentPreview reads up to maxEmbedContentRunes runes from a file (whole file fallback).
func ReadContentPreview(filePath string) (string, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return "", err
	}
	text := strings.TrimSpace(string(data))
	runes := []rune(text)
	if len(runes) > maxEmbedContentRunes {
		text = string(runes[:maxEmbedContentRunes])
	}
	return text, nil
}
