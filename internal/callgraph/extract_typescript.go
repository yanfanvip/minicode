package callgraph

import (
	"github.com/odvcencio/gotreesitter/grammars"
)

// Shared by JavaScript, TypeScript, and TSX grammars.
const jsTagsQuery = `
(function_declaration name: (identifier) @name) @definition.function
(generator_function_declaration name: (identifier) @name) @definition.function
(lexical_declaration (variable_declarator name: (identifier) @name value: (arrow_function))) @definition.function
(lexical_declaration (variable_declarator name: (identifier) @name value: (function_expression))) @definition.function
(class_declaration name: (type_identifier) @name) @definition.class
(class_declaration name: (identifier) @name) @definition.class
(method_definition name: (property_identifier) @name) @definition.method
(method_definition name: (identifier) @name) @definition.method
(interface_declaration name: (type_identifier) @name) @definition.interface
(enum_declaration name: (identifier) @name) @definition.type
(import_statement source: (string) @name) @reference.import
(call_expression function: (identifier) @name) @reference.call
(call_expression function: (member_expression property: (property_identifier) @name)) @reference.call
(new_expression constructor: (identifier) @name) @reference.call
(new_expression constructor: (member_expression property: (property_identifier) @name)) @reference.call
`

func extractJSFile(relPath, pkg string, src []byte, entry *grammars.LangEntry) (*fileSymbols, error) {
	return extractWithTagsQuery(relPath, pkg, src, entry, jsTagsQuery)
}
