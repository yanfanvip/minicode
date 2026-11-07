package callgraph

func init() {
	scopeRulesByLang["java"] = javaScopeRules
}

// Java scope rules. Method bodies are execution scopes; class/interface/enum/record
// bodies are containers so their members stay indexed.
const javaScopeQuery = `
(block) @scope.execution
(class_body) @scope.container
(interface_body) @scope.container
(enum_body) @scope.container
(for_statement body: (block) @scope.execution)
(while_statement body: (block) @scope.execution)
(if_statement consequence: (block) @scope.execution)
(catch_clause body: (block) @scope.execution)
(lambda_expression body: (block) @scope.execution)
`

// Locals: parameters, local variable declarations with optional type.
const javaLocalsQuery = `
(formal_parameter
  name: (identifier) @local.name
  type: (type_identifier) @local.type)

(formal_parameter
  name: (identifier) @local.name)

(local_variable_declaration
  declarator: (variable_declarator
    name: (identifier) @local.name)
  type: (type_identifier) @local.type)

(local_variable_declaration
  declarator: (variable_declarator
    name: (identifier) @local.name
    value: (object_creation_expression type: (type_identifier) @local.type)))

(local_variable_declaration
  declarator: (variable_declarator name: (identifier) @local.name))

(enhanced_for_statement
  name: (identifier) @local.name
  type: (type_identifier) @local.type)
`

// Qualified member access: obj.method() and obj.field.
const javaQualifiedQuery = `
(method_invocation
  object: (identifier) @qual.receiver
  name: (identifier) @qual.name) @qual.call

(field_access
  object: (identifier) @qual.receiver
  field: (identifier) @qual.name) @qual.at
`

// Plain identifier uses — targeted patterns instead of bare (identifier) to
// avoid matching every keyword and builtin name in the file.
const javaRefsQuery = `
(binary_expression left: (identifier) @ref.name)
(binary_expression right: (identifier) @ref.name)
(argument_list (identifier) @ref.name)
(return_statement (identifier) @ref.name)
(method_invocation object: (identifier) @ref.name)
(object_creation_expression type: (type_identifier) @ref.name)
`

// Imports are handled by the tags query.
const javaImportsQuery = `
(import_declaration (scoped_identifier) @import.path)
`

// Members: class/interface field declarations.
const javaMembersQuery = `
(field_declaration
  declarator: (variable_declarator name: (identifier) @member.name)
  type: (type_identifier) @member.type)

(field_declaration
  declarator: (variable_declarator name: (identifier) @member.name))
`

// Chains: two-level selector chains are removed for Java — narrow coverage,
// one extra AST pass per file for marginal resolution benefit.

var javaScopeRules = ScopeRules{
	Scopes:    javaScopeQuery,
	Locals:    javaLocalsQuery,
	Refs:      javaRefsQuery,
	Qualified: javaQualifiedQuery,
	Imports:   javaImportsQuery,
	Members:   javaMembersQuery,
}
