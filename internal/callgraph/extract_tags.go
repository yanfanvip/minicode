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
	out := &FileSymbols{RelPath: relPath}
	lang := entry.Language()
	err := withTree(entry.Name, lang, src, func(tree *gts.Tree) error {
		if err := withTagger(entry.Name, query, lang, func(tagger *gts.Tagger) error {
			for _, tag := range tagger.TagTree(tree) {
				appendTag(out, pkg, src, tag)
			}
			return nil
		}); err != nil {
			return err
		}
		// Name binding and interface collection share the tree, so they add no parse.
		resolveScopes(tree, src, entry.Name, lang, out)
		out.Interfaces = collectInterfaces(tree, src, entry.Name, lang, pkg)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("tagger %s: %w", entry.Name, err)
	}
	return out, nil
}

// appendTagsFromTree runs a tags query against an already-parsed tree, so a
// caller that needs several queries over one file only pays for a single parse.
func appendTagsFromTree(out *FileSymbols, pkg string, src []byte, tree *gts.Tree, entry *grammars.LangEntry, query string) error {
	if strings.TrimSpace(query) == "" {
		return nil
	}
	err := withTagger(entry.Name, query, entry.Language(), func(tagger *gts.Tagger) error {
		for _, tag := range tagger.TagTree(tree) {
			appendTag(out, pkg, src, tag)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("tagger %s: %w", entry.Name, err)
	}
	return nil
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
			EndLine:   byteToLine(src, tag.Range.EndByte),
			StartByte: tag.Range.StartByte,
			EndByte:   tag.Range.EndByte,
			NameStart: tag.NameRange.StartByte,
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
			NameStart: tag.NameRange.StartByte,
		})
	}
}
