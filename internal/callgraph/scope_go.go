package callgraph

func init() {
	scopeRulesByLang["go"] = goScopeRules
}

// Scope-opening nodes are the bodies, never the whole declaration, so that
// `func Foo()` leaves Foo resolvable at package level while everything written
// inside the braces is a local.
const goScopeQuery = `
(function_declaration body: (block) @scope.execution)
(method_declaration body: (block) @scope.execution)
(func_literal body: (block) @scope.execution)
(if_statement consequence: (block) @scope.execution)
(for_statement body: (block) @scope.execution)
(type_switch_statement) @scope.execution
(expression_switch_statement) @scope.execution
(select_statement) @scope.execution
`

// Locals: short declarations, var/const inside bodies, range clauses, parameters
// and method receivers. Parameters and receivers name nodes sit outside the body
// they are visible in, so those patterns pin the binding with @local.scope.
//
// The @local.type captures are what make `s := &Store{}` followed by `s.Save()`
// resolve to Store.Save.
const goLocalsQuery = `
(short_var_declaration
  left: (expression_list (identifier) @local.name)
  right: (expression_list (composite_literal type: (type_identifier) @local.type)))

(short_var_declaration
  left: (expression_list (identifier) @local.name)
  right: (expression_list (unary_expression operand: (composite_literal type: (type_identifier) @local.type))))

(short_var_declaration
  left: (expression_list (identifier) @local.name)
  right: (expression_list (call_expression
    function: (identifier) @_new
    arguments: (argument_list (type_identifier) @local.type)))
  (#eq? @_new "new"))

(short_var_declaration
  left: (expression_list (identifier) @local.name))

(var_declaration (var_spec name: (identifier) @local.name type: (type_identifier) @local.type))
(var_declaration (var_spec name: (identifier) @local.name))
(const_declaration (const_spec name: (identifier) @local.name))

(range_clause left: (expression_list (identifier) @local.name))

(function_declaration
  parameters: (parameter_list
    (parameter_declaration
      name: (identifier) @local.name
      type: [
        (type_identifier) @local.type
        (pointer_type (type_identifier) @local.type)
      ]))
  body: (block) @local.scope)

(method_declaration
  parameters: (parameter_list
    (parameter_declaration
      name: (identifier) @local.name
      type: [
        (type_identifier) @local.type
        (pointer_type (type_identifier) @local.type)
      ]))
  body: (block) @local.scope)

(function_declaration
  parameters: (parameter_list (parameter_declaration name: (identifier) @local.name))
  body: (block) @local.scope)

(method_declaration
  parameters: (parameter_list (parameter_declaration name: (identifier) @local.name))
  body: (block) @local.scope)

(method_declaration
  receiver: (parameter_list
    (parameter_declaration
      name: (identifier) @local.name
      type: [
        (type_identifier) @local.type
        (pointer_type (type_identifier) @local.type)
      ]))
  body: (block) @local.scope)
`

// Qualified member access, keyed on the call node so it lines up with the
// reference the tags query recorded.
const goQualifiedQuery = `
(call_expression
  function: (selector_expression
    operand: (identifier) @qual.receiver
    field: (field_identifier) @qual.name)) @qual.call
`

// Plain identifier uses, which the tags query ignores entirely because it only
// records calls and imports.
const goRefsQuery = `
(expression_list (identifier) @ref.name)
(binary_expression left: (identifier) @ref.name)
(binary_expression right: (identifier) @ref.name)
(argument_list (identifier) @ref.name)
(return_statement (expression_list (identifier) @ref.name))
(assignment_statement right: (expression_list (identifier) @ref.name))
(selector_expression operand: (identifier) @ref.name)
(composite_literal type: (type_identifier) @ref.name)
(parameter_declaration type: (type_identifier) @ref.name)
(pointer_type (type_identifier) @ref.name)
`

const goImportsQuery = `
(import_spec path: (interpreted_string_literal) @import.path)
(import_spec name: (package_identifier) @import.alias path: (interpreted_string_literal) @import.path)
`

var goScopeRules = ScopeRules{
	Scopes:    goScopeQuery,
	Locals:    goLocalsQuery,
	Refs:      goRefsQuery,
	Qualified: goQualifiedQuery,
	Imports:   goImportsQuery,
}
