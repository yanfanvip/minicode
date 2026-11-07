package callgraph

import (
	"github.com/odvcencio/gotreesitter/grammars"
)

// C# tags query. The grammar is named c_sharp in tree-sitter.
const csharpTagsQuery = `
(class_declaration name: (identifier) @name) @definition.type
(interface_declaration name: (identifier) @name) @definition.interface
(struct_declaration name: (identifier) @name) @definition.type
(enum_declaration name: (identifier) @name) @definition.type
(method_declaration name: (identifier) @name) @definition.method
(property_declaration name: (identifier) @name) @definition.field
(field_declaration name: (variable_declarator name: (identifier) @name)) @definition.field
(constructor_declaration name: (identifier) @name) @definition.constructor
(delegate_declaration name: (identifier) @name) @definition.function
(record_declaration name: (identifier) @name) @definition.type
(import_directive name: (identifier) @name) @reference.import
(call_expression function: (identifier) @name) @reference.call
(call_expression function: (member_access_expression name: (identifier) @name)) @reference.call
(object_creation_expression type: (identifier) @name) @reference.call
`

func extractCSharpFile(relPath, pkg string, src []byte, entry *grammars.LangEntry) (*FileSymbols, error) {
	return extractWithTagsQuery(relPath, pkg, src, entry, csharpTagsQuery)
}
