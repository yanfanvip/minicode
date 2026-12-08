package callgraph

import (
	"fmt"
	"strings"

	gts "github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars"
)

const goTagsQuery = `
(function_declaration name: (identifier) @name) @definition.function
(method_declaration
  receiver: (parameter_list
    (parameter_declaration
      type: [
        (type_identifier) @recv
        (pointer_type (type_identifier) @recv)
      ]))
  name: (field_identifier) @name) @definition.method
(type_declaration (type_spec name: (type_identifier) @name type: (interface_type))) @definition.interface
(type_declaration (type_spec name: (type_identifier) @name)) @definition.type
(const_spec name: (identifier) @name) @definition.constant
(var_spec name: (identifier) @name) @definition.variable
(call_expression function: (identifier) @name) @reference.call
(call_expression function: (selector_expression field: (field_identifier) @name)) @reference.call
(import_spec path: (interpreted_string_literal) @name) @reference.import
(field_declaration name: (field_identifier) @name) @definition.field
`

// goReceiverQuery re-captures the receiver type of each method declaration.
// goTagsQuery already matches the same shape, but Tagger flattens a match down
// to a single name/kind pair and drops the extra @recv capture, so the receiver
// has to be read from the raw query matches. Both run against one shared tree.
const goReceiverQuery = `
(method_declaration
  receiver: (parameter_list
    (parameter_declaration
      type: [
        (type_identifier) @recv
        (pointer_type (type_identifier) @recv)
      ]))
  name: (field_identifier) @name)
`

func extractGoFile(relPath, pkg string, src []byte, entry *grammars.LangEntry) (*FileSymbols, error) {
	out := &FileSymbols{RelPath: relPath}
	lang := entry.Language()
	err := withTree(entry.Name, lang, src, func(tree *gts.Tree) error {
		recvByNameByte := goReceiversFromTree(tree, src, entry.Name, lang)
		if err := withTagger(entry.Name, goTagsQuery, lang, func(tagger *gts.Tagger) error {
			appendGoTags(out, pkg, src, tagger.TagTree(tree), recvByNameByte)
			return nil
		}); err != nil {
			return err
		}
		// Name binding runs on the same tree, so it costs no extra parse.
		resolveScopes(tree, src, entry.Name, lang, out)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("go tagger: %w", err)
	}
	return out, nil
}

func appendGoTags(out *FileSymbols, pkg string, src []byte, tags []gts.Tag, recvByNameByte map[uint32]string) {
	// Each tag lands in exactly one of Defs/Refs, so len(tags) is a tight upper
	// bound on both. Pre-sizing here avoids the repeated grow+copy of appending
	// one symbol at a time (out is a fresh, empty FileSymbols at every call).
	if n := len(tags); n > 0 {
		if out.Defs == nil {
			out.Defs = make([]SymbolDef, 0, n)
		}
		if out.Refs == nil {
			out.Refs = make([]SymbolRef, 0, n)
		}
	}
	for _, tag := range tags {
		line := int(tag.Range.StartPoint.Row) + 1
		endLine := int(tag.Range.EndPoint.Row) + 1
		switch tag.Kind {
		case "definition.function":
			out.Defs = append(out.Defs, SymbolDef{
				Package:   pkg,
				Symbol:    tag.Name,
				Kind:      KindFunction,
				Line:      line,
				EndLine:   endLine,
				StartByte: tag.Range.StartByte,
				EndByte:   tag.Range.EndByte,
				NameStart: tag.NameRange.StartByte,
				Signature: signatureSpan(src, tag.Range),
			})
		case "definition.method":
			symbol := tag.Name
			if recv, ok := recvByNameByte[tag.NameRange.StartByte]; ok && recv != "" {
				symbol = recv + "." + tag.Name
			}
			out.Defs = append(out.Defs, SymbolDef{
				Package:   pkg,
				Symbol:    symbol,
				Kind:      KindMethod,
				Line:      line,
				EndLine:   endLine,
				StartByte: tag.Range.StartByte,
				EndByte:   tag.Range.EndByte,
				NameStart: tag.NameRange.StartByte,
				Signature: signatureSpan(src, tag.Range),
			})
		case "definition.type":
			out.Defs = append(out.Defs, SymbolDef{
				Package: pkg, Symbol: tag.Name, Kind: KindType,
				Line: line, EndLine: endLine, StartByte: tag.Range.StartByte, EndByte: tag.Range.EndByte,
				NameStart: tag.NameRange.StartByte,
			})
		case "definition.interface":
			out.Defs = append(out.Defs, SymbolDef{
				Package: pkg, Symbol: tag.Name, Kind: KindInterface,
				Line: line, EndLine: endLine, StartByte: tag.Range.StartByte, EndByte: tag.Range.EndByte,
				NameStart: tag.NameRange.StartByte,
			})
		case "definition.constant":
			out.Defs = append(out.Defs, SymbolDef{
				Package: pkg, Symbol: tag.Name, Kind: KindConst,
				Line: line, EndLine: endLine, StartByte: tag.Range.StartByte, EndByte: tag.Range.EndByte,
				NameStart: tag.NameRange.StartByte,
			})
		case "definition.variable":
			out.Defs = append(out.Defs, SymbolDef{
				Package: pkg, Symbol: tag.Name, Kind: KindVariable,
				Line: line, EndLine: endLine, StartByte: tag.Range.StartByte, EndByte: tag.Range.EndByte,
				NameStart: tag.NameRange.StartByte,
			})
		case "definition.field":
			// Struct fields are stored as KindField (was KindVariable before
			// KindField was added). They are qualified by their struct in
			// qualifyMembers, and the TypeRef on the field produces a
			// CallContains edge from the owning type to the field's type.
			out.Defs = append(out.Defs, SymbolDef{
				Package: pkg, Symbol: tag.Name, Kind: KindField,
				Line: line, EndLine: endLine, StartByte: tag.Range.StartByte, EndByte: tag.Range.EndByte,
				NameStart: tag.NameRange.StartByte,
			})
		case "reference.call":
			out.Refs = append(out.Refs, SymbolRef{
				Package: pkg, Name: tag.Name, RefKind: tag.Kind,
				Line: line, StartByte: tag.Range.StartByte, EndByte: tag.Range.EndByte,
				NameStart: tag.NameRange.StartByte,
			})
		case "reference.import":
			importPath := strings.Trim(tag.Name, `"`)
			if importPath == "" {
				continue
			}
			out.Refs = append(out.Refs, SymbolRef{
				Package: pkg, Name: importPath, RefKind: tag.Kind,
				Line: line, StartByte: tag.Range.StartByte, EndByte: tag.Range.EndByte,
			})
		}
	}
}

// goReceiversFromTree maps each method name's start byte to its receiver type,
// reusing the caller's tree instead of reparsing the file.
func goReceiversFromTree(tree *gts.Tree, src []byte, langName string, lang *gts.Language) map[uint32]string {
	out := make(map[uint32]string)
	q, err := cachedQuery(langName, goReceiverQuery, lang)
	if err != nil {
		return out
	}
	for _, m := range q.Execute(tree) {
		var recv, name string
		var nameStart uint32
		for _, c := range m.Captures {
			switch c.Name {
			case "recv":
				recv = c.Node.Text(src)
			case "name":
				name = c.Node.Text(src)
				nameStart = c.Node.StartByte()
			}
		}
		if recv != "" && name != "" {
			out[nameStart] = recv
		}
	}
	return out
}
