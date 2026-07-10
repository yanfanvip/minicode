package callgraph

import (
	"github.com/odvcencio/gotreesitter/grammars"
)

const pythonTagsQuery = `
(function_definition name: (identifier) @name) @definition.function
(class_definition name: (identifier) @name) @definition.class
(decorated_definition definition: (function_definition name: (identifier) @name)) @definition.function
(decorated_definition definition: (class_definition name: (identifier) @name)) @definition.class
(import_statement name: (dotted_name) @name) @reference.import
(import_from_statement module_name: (dotted_name) @name) @reference.import
(import_from_statement module_name: (relative_import) @name) @reference.import
(call function: (identifier) @name) @reference.call
(call function: (attribute attribute: (identifier) @name)) @reference.call
`

func extractPythonFile(relPath, pkg string, src []byte, entry *grammars.LangEntry) (*FileSymbols, error) {
	return extractWithTagsQuery(relPath, pkg, src, entry, pythonTagsQuery)
}
