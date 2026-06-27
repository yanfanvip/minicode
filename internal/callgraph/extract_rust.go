package callgraph

import (
	gts "github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars"
)

const rustTagsQuery = `
(function_item name: (identifier) @name) @definition.function
(struct_item name: (type_identifier) @name) @definition.type
(enum_item name: (type_identifier) @name) @definition.type
(trait_item name: (type_identifier) @name) @definition.interface
(const_item name: (identifier) @name) @definition.constant
(static_item name: (identifier) @name) @definition.variable
(use_declaration argument: (identifier) @name) @reference.import
(use_declaration argument: (scoped_identifier) @name) @reference.import
(call_expression function: (identifier) @name) @reference.call
(call_expression function: (field_expression field: (field_identifier) @name)) @reference.call
(call_expression function: (scoped_identifier path: (identifier) name: (identifier) @name)) @reference.call
`

func extractRustFile(relPath, pkg string, src []byte, entry *grammars.LangEntry) (*fileSymbols, error) {
	fs, err := extractWithTagsQuery(relPath, pkg, src, entry, rustTagsQuery)
	if err != nil {
		return nil, err
	}
	lang := entry.Language()
	methods, err := extractRustImplMethods(src, lang, pkg)
	if err != nil {
		return fs, nil
	}
	fs.Defs = append(fs.Defs, methods...)
	return fs, nil
}

func extractRustImplMethods(src []byte, lang *gts.Language, pkg string) ([]symbolDef, error) {
	q, err := gts.NewQuery(`
(impl_item
  type: [
    (type_identifier) @type
    (scoped_type_identifier name: (type_identifier) @type)
  ]
  (function_item name: (identifier) @name) @method)
`, lang)
	if err != nil {
		return nil, err
	}
	parser := gts.NewParser(lang)
	tree, err := parser.Parse(src)
	if err != nil || tree.RootNode() == nil {
		return nil, err
	}
	defer tree.Release()

	var defs []symbolDef
	for _, m := range q.Execute(tree) {
		var typ, name string
		var start, end uint32
		var line int
		for _, c := range m.Captures {
			switch c.Name {
			case "type":
				typ = c.Node.Text(src)
			case "name":
				name = c.Node.Text(src)
			case "method":
				start = c.Node.StartByte()
				end = c.Node.EndByte()
				line = int(c.Node.StartPoint().Row) + 1
			}
		}
		if typ == "" || name == "" {
			continue
		}
		defs = append(defs, symbolDef{
			Package:   pkg,
			Symbol:    typ + "." + name,
			Kind:      KindMethod,
			Line:      line,
			StartByte: start,
			EndByte:   end,
			Signature: truncateSignature(textSpan(src, gts.Range{StartByte: start, EndByte: end})),
		})
	}
	return defs, nil
}
