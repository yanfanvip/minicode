package callgraph

import (
	"fmt"
	"strings"

	gts "github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars"
)

func extractWithTagsQuery(relPath, pkg string, src []byte, entry *grammars.LangEntry, query string) (*FileSymbols, error) {
	if strings.TrimSpace(query) == "" {
		return &FileSymbols{RelPath: relPath}, nil
	}
	lang := entry.Language()
	tagger, err := gts.NewTagger(lang, query)
	if err != nil {
		return nil, fmt.Errorf("tagger %s: %w", entry.Name, err)
	}
	out := &FileSymbols{RelPath: relPath}
	for _, tag := range tagger.Tag(src) {
		appendTag(out, pkg, src, tag)
	}
	return out, nil
}

func appendTag(out *FileSymbols, pkg string, src []byte, tag gts.Tag) {
	line := int(tag.Range.StartPoint.Row) + 1
	switch {
	case strings.HasPrefix(tag.Kind, "definition."):
		out.Defs = append(out.Defs, SymbolDef{
			Package:   pkg,
			Symbol:    tag.Name,
			Kind:      nodeKindFromDefinition(tag.Kind),
			Line:      line,
			StartByte: tag.Range.StartByte,
			EndByte:   tag.Range.EndByte,
			Signature: truncateSignature(textSpan(src, tag.Range)),
		})
	case strings.HasPrefix(tag.Kind, "reference."):
		name := tag.Name
		if tag.Kind == "reference.import" {
			name = strings.Trim(name, `"'`)
		}
		if name == "" {
			return
		}
		out.Refs = append(out.Refs, SymbolRef{
			Package:   pkg,
			Name:      name,
			RefKind:   tag.Kind,
			Line:      line,
			StartByte: tag.Range.StartByte,
			EndByte:   tag.Range.EndByte,
		})
	}
}
