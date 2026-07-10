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
(import_spec path: (interpreted_string_literal) @path) @reference.import
`

func extractGoFile(relPath, pkg string, src []byte, entry *grammars.LangEntry) (*FileSymbols, error) {
	lang := entry.Language()
	tagger, err := gts.NewTagger(lang, goTagsQuery)
	if err != nil {
		return nil, fmt.Errorf("go tagger: %w", err)
	}

	recvByNameByte := assocGoReceivers(src, lang)
	out := &FileSymbols{RelPath: relPath}

	for _, tag := range tagger.Tag(src) {
		line := int(tag.Range.StartPoint.Row) + 1
		switch tag.Kind {
		case "definition.function":
			out.Defs = append(out.Defs, SymbolDef{
				Package:   pkg,
				Symbol:    tag.Name,
				Kind:      KindFunction,
				Line:      line,
				StartByte: tag.Range.StartByte,
				EndByte:   tag.Range.EndByte,
				Signature: truncateSignature(textSpan(src, tag.Range)),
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
				StartByte: tag.Range.StartByte,
				EndByte:   tag.Range.EndByte,
				Signature: truncateSignature(textSpan(src, tag.Range)),
			})
		case "definition.type":
			out.Defs = append(out.Defs, SymbolDef{
				Package: pkg, Symbol: tag.Name, Kind: KindType,
				Line: line, StartByte: tag.Range.StartByte, EndByte: tag.Range.EndByte,
			})
		case "definition.interface":
			out.Defs = append(out.Defs, SymbolDef{
				Package: pkg, Symbol: tag.Name, Kind: KindInterface,
				Line: line, StartByte: tag.Range.StartByte, EndByte: tag.Range.EndByte,
			})
		case "definition.constant":
			out.Defs = append(out.Defs, SymbolDef{
				Package: pkg, Symbol: tag.Name, Kind: KindConst,
				Line: line, StartByte: tag.Range.StartByte, EndByte: tag.Range.EndByte,
			})
		case "definition.variable":
			out.Defs = append(out.Defs, SymbolDef{
				Package: pkg, Symbol: tag.Name, Kind: KindVariable,
				Line: line, StartByte: tag.Range.StartByte, EndByte: tag.Range.EndByte,
			})
		case "reference.call":
			out.Refs = append(out.Refs, SymbolRef{
				Package: pkg, Name: tag.Name, RefKind: tag.Kind,
				Line: line, StartByte: tag.Range.StartByte, EndByte: tag.Range.EndByte,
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
	return out, nil
}

func assocGoReceivers(src []byte, lang *gts.Language) map[uint32]string {
	out := make(map[uint32]string)
	q, err := gts.NewQuery(`
(method_declaration
  receiver: (parameter_list
    (parameter_declaration
      type: [
        (type_identifier) @recv
        (pointer_type (type_identifier) @recv)
      ]))
  name: (field_identifier) @name)
`, lang)
	if err != nil {
		return out
	}
	parser := gts.NewParser(lang)
	tree, err := parser.Parse(src)
	if err != nil || tree.RootNode() == nil {
		return out
	}
	defer tree.Release()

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
