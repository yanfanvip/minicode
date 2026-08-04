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

// An impl block's methods live inside a declaration_list, not directly under
// impl_item; matching function_item as a direct child never fires.
const rustImplMethodQuery = `
(impl_item
  type: [
    (type_identifier) @type
    (scoped_type_identifier name: (type_identifier) @type)
  ]
  body: (declaration_list
    (function_item name: (identifier) @name) @method))
`

func extractRustFile(relPath, pkg string, src []byte, entry *grammars.LangEntry) (*FileSymbols, error) {
	out := &FileSymbols{RelPath: relPath}
	lang := entry.Language()
	err := withTree(entry.Name, lang, src, func(tree *gts.Tree) error {
		if err := appendTagsFromTree(out, pkg, src, tree, entry, rustTagsQuery); err != nil {
			return err
		}
		// Impl methods are a bonus pass: a failure here still leaves the tags
		// above usable, matching the previous behaviour.
		methods, err := rustImplMethodsFromTree(tree, src, entry.Name, lang, pkg)
		if err == nil {
			out.Defs = append(out.Defs, methods...)
		}
		resolveScopes(tree, src, entry.Name, lang, out)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// rustImplMethodsFromTree qualifies impl-block methods with their type, reusing
// the caller's tree instead of reparsing the file.
func rustImplMethodsFromTree(tree *gts.Tree, src []byte, langName string, lang *gts.Language, pkg string) ([]SymbolDef, error) {
	q, err := cachedQuery(langName, rustImplMethodQuery, lang)
	if err != nil {
		return nil, err
	}

	var defs []SymbolDef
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
		defs = append(defs, SymbolDef{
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
