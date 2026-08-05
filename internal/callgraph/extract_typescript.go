package callgraph

import (
	"github.com/odvcencio/gotreesitter/grammars"
)

// javascriptTagsQuery is for plain JS (.js/.mjs/.cjs). Do not use type_identifier
// or interface_declaration — those nodes exist only in the TypeScript grammar.
const javascriptTagsQuery = `
(function_declaration name: (identifier) @name) @definition.function
(generator_function_declaration name: (identifier) @name) @definition.function
(lexical_declaration (variable_declarator name: (identifier) @name value: (arrow_function))) @definition.function
(lexical_declaration (variable_declarator name: (identifier) @name value: (function_expression))) @definition.function
(class_declaration name: (identifier) @name) @definition.class
(method_definition name: (property_identifier) @name) @definition.method
(method_definition name: (identifier) @name) @definition.method

; export named declarations
(export_statement (function_declaration name: (identifier) @name)) @definition.function
(export_statement (class_declaration name: (identifier) @name)) @definition.class
(export_statement (lexical_declaration (variable_declarator name: (identifier) @name))) @definition.constant

(import_statement source: (string) @name) @reference.import
(call_expression function: (identifier) @name) @reference.call
(call_expression function: (member_expression property: (property_identifier) @name)) @reference.call
(new_expression constructor: (identifier) @name) @reference.call
(new_expression constructor: (member_expression property: (property_identifier) @name)) @reference.call
`

// typescriptTagsQuery adds TS-only constructs (type_identifier, interfaces, enums).
const typescriptTagsQuery = `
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

; export named declarations
(export_statement (function_declaration name: (identifier) @name)) @definition.function
(export_statement (class_declaration name: (type_identifier) @name)) @definition.class
(export_statement (lexical_declaration (variable_declarator name: (identifier) @name))) @definition.constant
(export_statement (interface_declaration name: (type_identifier) @name)) @definition.interface
(export_statement (enum_declaration name: (identifier) @name)) @definition.type

; TypeScript generics: type_alias_declaration
(type_alias_declaration name: (type_identifier) @name) @definition.type

; decorators
(decorator (identifier) @name) @reference.call
(decorator (member_expression property: (property_identifier) @name)) @reference.call

(import_statement source: (string) @name) @reference.import
(call_expression function: (identifier) @name) @reference.call
(call_expression function: (member_expression property: (property_identifier) @name)) @reference.call
(new_expression constructor: (identifier) @name) @reference.call
(new_expression constructor: (member_expression property: (property_identifier) @name)) @reference.call
`

func extractJSFile(relPath, pkg string, src []byte, entry *grammars.LangEntry) (*FileSymbols, error) {
	query := javascriptTagsQuery
	if entry.Name == "typescript" || entry.Name == "tsx" {
		query = typescriptTagsQuery
	}
	return extractWithTagsQuery(relPath, pkg, src, entry, query)
}
