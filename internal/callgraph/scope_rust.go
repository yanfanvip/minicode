package callgraph

func init() {
	scopeRulesByLang["rust"] = rustScopeRules
}

// Rust scope rules. Function bodies are execution scopes; struct/enum/union/trait
// bodies are containers so their members stay indexed.
// This grammar uses declaration_list for all body-like containers.
const rustScopeQuery = `
(block) @scope.execution
(struct_item body: (declaration_list) @scope.container)
(enum_item body: (declaration_list) @scope.container)
(trait_item body: (declaration_list) @scope.container)
(impl_item body: (declaration_list) @scope.container)
(for_expression body: (block) @scope.execution)
(while_expression body: (block) @scope.execution)
(if_expression consequence: (block) @scope.execution)
(loop_expression body: (block) @scope.execution)
(closure_expression body: (block) @scope.execution)
`

// Locals: parameters, let declarations, for loop variables.
const rustLocalsQuery = `
(parameter
  pattern: (identifier) @local.name
  type: (type_identifier) @local.type)

(parameter
  pattern: (identifier) @local.name)

(let_declaration
  pattern: (identifier) @local.name
  type: (type_identifier) @local.type)

(let_declaration
  pattern: (identifier) @local.name
  value: (call_expression function: (identifier) @local.type))

(let_declaration
  pattern: (identifier) @local.name)

(for_expression
  pattern: (identifier) @local.name)
`

// Qualified member access: self.method() and obj.field.
const rustQualifiedQuery = `
(call_expression
  function: (field_expression
    value: (identifier) @qual.receiver
    field: (identifier) @qual.name)) @qual.call

(field_expression
  value: (identifier) @qual.receiver
  field: (field_identifier) @qual.name) @qual.at
`

// Plain identifier uses — targeted patterns instead of bare (identifier) to
// avoid matching every keyword and builtin name in the file.
const rustRefsQuery = `
(binary_expression left: (identifier) @ref.name)
(binary_expression right: (identifier) @ref.name)
(arguments (identifier) @ref.name)
(return_expression (identifier) @ref.name)
(call_expression function: (identifier) @ref.name)
`

// Imports.
const rustImportsQuery = `
(use_declaration argument: (identifier) @import.path)
(use_declaration argument: (scoped_identifier) @import.path)
`

// Members: struct field declarations.
const rustMembersQuery = `
(field_declaration
  name: (identifier) @member.name
  type: (type_identifier) @member.type)

(field_declaration
  name: (identifier) @member.name)
`

// Chains: two-level selector chains are removed for Rust — narrow coverage,
// one extra AST pass per file for marginal resolution benefit.

var rustScopeRules = ScopeRules{
	Scopes:    rustScopeQuery,
	Locals:    rustLocalsQuery,
	Refs:      rustRefsQuery,
	Qualified: rustQualifiedQuery,
	Imports:   rustImportsQuery,
	Members:   rustMembersQuery,
}
