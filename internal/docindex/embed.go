package docindex

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
)

const maxEmbedContentRunes = 4000

// Embedder computes vector embeddings for semantic search.
type Embedder interface {
	Embed(ctx context.Context, inputs []string) ([][]float32, error)
}

// BuildEmbedText assembles the text that is embedded for a document page.
func BuildEmbedText(docPath string, labels []string, contentPreview string) string {
	var b strings.Builder
	b.WriteString(filepath.ToSlash(docPath))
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

// BuildSummary creates a short markdown summary for notes and search previews.
func BuildSummary(relPath string, labels []string, contentPreview string) string {
	var b strings.Builder
	b.WriteString("# ")
	b.WriteString(filepath.Base(relPath))
	b.WriteString("\n\n")
	b.WriteString("**路径:** `")
	b.WriteString(filepath.ToSlash(relPath))
	b.WriteString("`\n\n")
	if len(labels) > 0 {
		b.WriteString("**主题:** ")
		b.WriteString(strings.Join(labels, " · "))
		b.WriteString("\n\n")
	}
	preview := strings.TrimSpace(contentPreview)
	if preview != "" {
		b.WriteString("## 摘要\n\n")
		if len([]rune(preview)) > 800 {
			preview = string([]rune(preview)[:800]) + "…"
		}
		b.WriteString(preview)
		b.WriteString("\n")
	}
	return b.String()
}

// ReadContentPreview reads up to maxEmbedContentRunes runes from a file.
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

// ComputeEmbedding returns the embedding vector for a page entry's source file.
func ComputeEmbedding(ctx context.Context, embedder Embedder, docPath string, labels []string) ([]float32, string, error) {
	if embedder == nil {
		return nil, "", fmt.Errorf("embedder unavailable")
	}
	preview, err := ReadContentPreview(docPath)
	if err != nil {
		return nil, "", fmt.Errorf("read preview: %w", err)
	}
	text := BuildEmbedText(docPath, labels, preview)
	vecs, err := embedder.Embed(ctx, []string{text})
	if err != nil {
		return nil, "", err
	}
	if len(vecs) == 0 || len(vecs[0]) == 0 {
		return nil, "", fmt.Errorf("empty embedding vector")
	}
	rel, _ := filepath.Rel(filepath.Dir(docPath), docPath)
	if rel == "." {
		rel = filepath.Base(docPath)
	}
	return vecs[0], BuildSummary(rel, labels, preview), nil
}

func floatsToBytes(f []float32) []byte {
	buf := make([]byte, len(f)*4)
	for i, v := range f {
		binary.LittleEndian.PutUint32(buf[i*4:], math.Float32bits(v))
	}
	return buf
}

func bytesToFloats(b []byte) []float32 {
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
