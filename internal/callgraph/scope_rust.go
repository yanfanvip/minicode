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

// Plain identifier uses.
const rustRefsQuery = `
(identifier) @ref.name
`

// Imports.
const rustImportsQuery = `
(use_declaration argument: (identifier) @import.path)
(use_declaration argument: (scoped_identifier) @import.path)
`

// Assignment targets.
const rustWritesQuery = `
(assignment_expression left: (identifier) @write.name)
`

// Members: struct field declarations.
const rustMembersQuery = `
(field_declaration
  name: (identifier) @member.name
  type: (type_identifier) @member.type)

(field_declaration
  name: (identifier) @member.name)
`

// Two-level member access: a.b.c
const rustChainsQuery = `
(field_expression
  value: (field_expression
    value: (identifier) @chain.root
    field: (field_identifier) @chain.mid)
  field: (field_identifier) @chain.name)
`

var rustScopeRules = ScopeRules{
	Scopes:    rustScopeQuery,
	Locals:    rustLocalsQuery,
	Refs:      rustRefsQuery,
	Qualified: rustQualifiedQuery,
	Imports:   rustImportsQuery,
	Writes:    rustWritesQuery,
	Members:   rustMembersQuery,
	Chains:    rustChainsQuery,
}