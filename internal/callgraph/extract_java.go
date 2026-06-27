package callgraph

import (
	"regexp"

	"github.com/odvcencio/gotreesitter/grammars"
)

var javaPackageRE = regexp.MustCompile(`(?m)^package\s+([\w.]+)\s*;`)

const javaTagsQuery = `
(class_declaration name: (identifier) @name) @definition.class
(interface_declaration name: (identifier) @name) @definition.interface
(enum_declaration name: (identifier) @name) @definition.type
(method_declaration name: (identifier) @name) @definition.method
(constructor_declaration name: (identifier) @name) @definition.constructor
(field_declaration declarator: (variable_declarator name: (identifier) @name)) @definition.variable
(import_declaration (scoped_identifier) @name) @reference.import
(method_invocation name: (identifier) @name) @reference.call
(object_creation_expression type: (type_identifier) @name) @reference.call
`

func extractJavaFile(relPath, pkg string, src []byte, entry *grammars.LangEntry) (*fileSymbols, error) {
	if m := javaPackageRE.FindSubmatch(src); len(m) > 1 {
		pkg = string(m[1])
	}
	return extractWithTagsQuery(relPath, pkg, src, entry, javaTagsQuery)
}
