package callgraph

func init() {
	scopeRulesByLang["typescript"] = tsScopeRules
	scopeRulesByLang["tsx"] = tsScopeRules
	scopeRulesByLang["javascript"] = jsScopeRules
}

// Bodies open scopes; a class body is a container so its methods stay indexed.
const tsScopeQuery = `
(function_declaration body: (statement_block) @scope.execution)
(method_definition body: (statement_block) @scope.execution)
(arrow_function body: (statement_block) @scope.execution)
(class_body) @scope.container
(for_statement body: (statement_block) @scope.execution)
(while_statement body: (statement_block) @scope.execution)
(catch_clause body: (statement_block) @scope.execution)
`

// `const s = new Store()` and `let s: Store` both give s a type, which is what
// makes s.save() resolve to Store.save.
const tsLocalsQuery = `
(variable_declarator
  name: (identifier) @local.name
  value: (new_expression constructor: (identifier) @local.type))

(variable_declarator
  name: (identifier) @local.name
  type: (type_annotation (type_identifier) @local.type))

(variable_declarator name: (identifier) @local.name)

(function_declaration
  parameters: (formal_parameters
    (required_parameter
      pattern: (identifier) @local.name
      type: (type_annotation (type_identifier) @local.type)))
  body: (statement_block) @local.scope)

(function_declaration
  parameters: (formal_parameters (required_parameter pattern: (identifier) @local.name))
  body: (statement_block) @local.scope)

(method_definition
  parameters: (formal_parameters (required_parameter pattern: (identifier) @local.name))
  body: (statement_block) @local.scope)
`

// `this` is not an identifier node, so it needs its own alternative here or
// this.method() calls arrive with no receiver at all.
const tsQualifiedQuery = `
(call_expression
  function: (member_expression
    object: (identifier) @qual.receiver
    property: (property_identifier) @qual.name)) @qual.call

(call_expression
  function: (member_expression
    object: (this) @qual.receiver
    property: (property_identifier) @qual.name)) @qual.call
`

// Binds `this` inside a class's method bodies to the class itself.
const tsSelfQuery = `
(class_declaration
  name: (type_identifier) @self.type
  body: (class_body
    (method_definition body: (statement_block) @self.scope)))
`

const tsRefsQuery = `
(arguments (identifier) @ref.name)
(binary_expression left: (identifier) @ref.name)
(binary_expression right: (identifier) @ref.name)
(return_statement (identifier) @ref.name)
(member_expression object: (identifier) @ref.name)
(new_expression constructor: (identifier) @ref.name)
`

const tsImportsQuery = `
(import_statement source: (string) @import.path)
(import_statement
  (import_clause (namespace_import (identifier) @import.alias))
  source: (string) @import.path)
`

const tsWritesQuery = `
(assignment_expression left: (identifier) @write.name)
(assignment_expression left: (member_expression property: (property_identifier) @write.name))
(augmented_assignment_expression left: (identifier) @write.name)
(update_expression argument: (identifier) @write.name)
`

const tsMembersQuery = `
(class_declaration
  name: (type_identifier) @member.owner
  body: (class_body (method_definition name: (property_identifier) @member.name)))
(class_declaration
  name: (type_identifier) @member.owner
  body: (class_body (public_field_definition
    name: (property_identifier) @member.name
    type: (type_annotation (type_identifier) @member.type))))
(class_declaration
  name: (type_identifier) @member.owner
  body: (class_body (public_field_definition name: (property_identifier) @member.name)))
`

const tsChainsQuery = `
(member_expression
  object: (member_expression
    object: (identifier) @chain.root
    property: (property_identifier) @chain.mid)
  property: (property_identifier) @chain.name)
`

const jsMembersQuery = `
(class_declaration
  name: (identifier) @member.owner
  body: (class_body (method_definition name: (property_identifier) @member.name)))
(class_declaration
  name: (identifier) @member.owner
  body: (class_body (field_definition name: (property_identifier) @member.name)))
`

var tsScopeRules = ScopeRules{
	Scopes:       tsScopeQuery,
	Locals:       tsLocalsQuery,
	Refs:         tsRefsQuery,
	Qualified:    tsQualifiedQuery,
	Imports:      tsImportsQuery,
	Writes:       tsWritesQuery,
	Members:      tsMembersQuery,
	Chains:       tsChainsQuery,
	SelfBindings: tsSelfQuery,
	SelfName:     "this",
}

// JavaScript shares the scope shape but has no type annotations and spells
// parameters as bare identifiers rather than required_parameter.
const jsLocalsQuery = `
(variable_declarator
  name: (identifier) @local.name
  value: (new_expression constructor: (identifier) @local.type))

(variable_declarator name: (identifier) @local.name)

(function_declaration
  parameters: (formal_parameters (identifier) @local.name)
  body: (statement_block) @local.scope)

(method_definition
  parameters: (formal_parameters (identifier) @local.name)
  body: (statement_block) @local.scope)
`

var jsScopeRules = ScopeRules{
	Scopes:       tsScopeQuery,
	Locals:       jsLocalsQuery,
	Refs:         tsRefsQuery,
	Qualified:    tsQualifiedQuery,
	Imports:      tsImportsQuery,
	Writes:       tsWritesQuery,
	Members:      jsMembersQuery,
	Chains:       tsChainsQuery,
	SelfBindings: jsSelfQuery,
	SelfName:     "this",
}

// JavaScript spells the class name as an identifier, not a type_identifier.
const jsSelfQuery = `
(class_declaration
  name: (identifier) @self.type
  body: (class_body
    (method_definition body: (statement_block) @self.scope)))
`
