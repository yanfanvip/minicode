package callgraph

func init() {
	scopeRulesByLang["c"] = cScopeRules
	scopeRulesByLang["cpp"] = cppScopeRules
	scopeRulesByLang["cuda"] = cppScopeRules
}

// ── C scope rules ────────────────────────────────────────────────────────────
// C grammar: compound_statement is the body node, no class_specifier, no
// lambda_expression, no new_expression, no range_based_for_statement.
var cScopeRules = ScopeRules{
	Scopes: `
(function_definition body: (compound_statement) @scope.execution)
(declaration (function_declarator (parameter_list) (compound_statement) @scope.execution)?)
(struct_specifier body: (field_declaration_list) @scope.container)
(for_statement body: (compound_statement) @scope.execution)
(while_statement body: (compound_statement) @scope.execution)
(if_statement consequence: (compound_statement) @scope.execution)
(case_statement value: (compound_statement) @scope.execution)
`,
	Locals: `
(parameter_declaration
  declarator: (identifier) @local.name
  type: (type_identifier) @local.type)

(parameter_declaration
  declarator: (identifier) @local.name)

(init_declarator
  declarator: (identifier) @local.name
  type: (type_identifier) @local.type)

(init_declarator
  declarator: (identifier) @local.name)
`,
	Qualified: `
(call_expression
  function: (field_expression
    argument: (identifier) @qual.receiver
    field: (field_identifier) @qual.name)) @qual.call

(field_expression
  argument: (identifier) @qual.receiver
  field: (field_identifier) @qual.name) @qual.at
`,
	Refs: `
(identifier) @ref.name
`,
	Imports: `
(preproc_include path: (string_literal) @import.path)
`,
	Writes: `
(assignment_expression left: (identifier) @write.name)
`,
}

// ── C++ scope rules ──────────────────────────────────────────────────────────
// C++ grammar adds class_specifier, lambda_expression, new_expression,
// range_based_for_statement, field_initializer_list on top of the C subset.
const cppScopeQuery = `
(function_definition body: (compound_statement) @scope.execution)
(declaration (function_declarator (parameter_list) (field_initializer_list)? (compound_statement) @scope.execution)?)
(class_specifier body: (field_declaration_list) @scope.container)
(struct_specifier body: (field_declaration_list) @scope.container)
(for_statement body: (compound_statement) @scope.execution)
(while_statement body: (compound_statement) @scope.execution)
(if_statement consequence: (compound_statement) @scope.execution)
(case_statement value: (compound_statement) @scope.execution)
(lambda_expression body: (compound_statement) @scope.execution)
`

const cppLocalsQuery = `
(parameter_declaration
  declarator: (identifier) @local.name
  type: (type_identifier) @local.type)

(parameter_declaration
  declarator: (identifier) @local.name)

(init_declarator
  declarator: (identifier) @local.name
  type: (type_identifier) @local.type)

(init_declarator
  declarator: (identifier) @local.name
  value: (new_expression type: (type_identifier) @local.type))

(init_declarator
  declarator: (identifier) @local.name)
`

const cppQualifiedQuery = `
(call_expression
  function: (field_expression
    argument: (identifier) @qual.receiver
    field: (field_identifier) @qual.name)) @qual.call

(field_expression
  argument: (identifier) @qual.receiver
  field: (field_identifier) @qual.name) @qual.at
`

const cppRefsQuery = `
(identifier) @ref.name
`

// Imports: #include directives.
const cppImportsQuery = `
(preproc_include path: (string_literal) @import.path)
(preproc_include path: (system_lib_string) @import.path)
`

// Assignment targets.
const cppWritesQuery = `
(assignment_expression left: (identifier) @write.name)
(assignment_expression left: (field_expression field: (field_identifier) @write.name))
(update_expression argument: (identifier) @write.name)
`

// Members: class/struct field declarations.
const cppMembersQuery = `
(field_declaration
  declarator: (field_identifier) @member.name
  type: (type_identifier) @member.type)

(field_declaration
  declarator: (field_identifier) @member.name)
`

// Two-level member access: a.b.c
const cppChainsQuery = `
(field_expression
  argument: (field_expression
    argument: (identifier) @chain.root
    field: (field_identifier) @chain.mid)
  field: (field_identifier) @chain.name)
`

var cppScopeRules = ScopeRules{
	Scopes:    cppScopeQuery,
	Locals:    cppLocalsQuery,
	Refs:      cppRefsQuery,
	Qualified: cppQualifiedQuery,
	Imports:   cppImportsQuery,
	Writes:    cppWritesQuery,
	Members:   cppMembersQuery,
	Chains:    cppChainsQuery,
}