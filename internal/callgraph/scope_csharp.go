package callgraph

func init() {
	scopeRulesByLang["c_sharp"] = csharpScopeRules
	scopeRulesByLang["csharp"] = csharpScopeRules
}

// C# scope rules. Method bodies are execution scopes; class/struct/interface/enum
// bodies are containers so their members stay indexed.
// The tree-sitter c_sharp grammar uses 'block' for bodies and does not have
// type_identifier, class_body, struct_body, etc. — it uses 'identifier' for
// type names and 'declaration_list' for body containers.
const csharpScopeQuery = `
(block) @scope.execution
(class_declaration body: (declaration_list) @scope.container)
(struct_declaration body: (declaration_list) @scope.container)
(interface_declaration body: (declaration_list) @scope.container)
(enum_declaration body: (declaration_list) @scope.container)
(for_statement body: (block) @scope.execution)
(foreach_statement body: (block) @scope.execution)
(while_statement body: (block) @scope.execution)
(if_statement body: (block) @scope.execution)
(catch_clause body: (block) @scope.execution)
(lambda_expression body: (block) @scope.execution)
`

// Locals: parameters, local variables with optional type.
// C# grammar uses 'identifier' (not type_identifier) for type names.
const csharpLocalsQuery = `
(parameter
  name: (identifier) @local.name
  type: (identifier) @local.type)

(parameter
  name: (identifier) @local.name
  type: (predefined_type) @local.type)

(parameter
  name: (identifier) @local.name
  type: (type) @local.type)

(parameter
  name: (identifier) @local.name)

(variable_declaration
  (variable_declarator name: (identifier) @local.name)
  type: (identifier) @local.type)

(variable_declaration
  (variable_declarator name: (identifier) @local.name
    value: (object_creation_expression type: (identifier) @local.type)))

(variable_declaration
  (variable_declarator name: (identifier) @local.name))

(foreach_statement
  name: (identifier) @local.name
  type: (identifier) @local.type)
`

// Qualified member access: obj.Method() and obj.Field.
const csharpQualifiedQuery = `
(invocation_expression
  function: (member_access_expression
    expression: (identifier) @qual.receiver
    name: (identifier) @qual.name)) @qual.call

(member_access_expression
  expression: (identifier) @qual.receiver
  name: (identifier) @qual.name) @qual.at
`

// Plain identifier uses.
const csharpRefsQuery = `
(identifier) @ref.name
`

// Imports.
const csharpImportsQuery = `
(using_directive name: (identifier) @import.path)
(using_directive name: (qualified_name) @import.path)
`

// Assignment targets.
const csharpWritesQuery = `
(assignment_expression left: (identifier) @write.name)
`

// Members: class/struct field declarations.
const csharpMembersQuery = `
(field_declaration
  (variable_declarator name: (identifier) @member.name)
  type: (identifier) @member.type)

(field_declaration
  (variable_declarator name: (identifier) @member.name))
`

// Two-level member access: a.b.c
const csharpChainsQuery = `
(member_access_expression
  expression: (member_access_expression
    expression: (identifier) @chain.root
    name: (identifier) @chain.mid)
  name: (identifier) @chain.name)
`

var csharpScopeRules = ScopeRules{
	Scopes:    csharpScopeQuery,
	Locals:    csharpLocalsQuery,
	Refs:      csharpRefsQuery,
	Qualified: csharpQualifiedQuery,
	Imports:   csharpImportsQuery,
	Writes:    csharpWritesQuery,
	Members:   csharpMembersQuery,
	Chains:    csharpChainsQuery,
}