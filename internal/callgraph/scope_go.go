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
// Qualified member access, keyed on the call node so it lines up with the
// reference the tags query recorded.
// Plain identifier uses, which the tags query ignores entirely because it only
// records calls and imports.
// Struct fields, owned by the struct they are declared in. Methods already carry
// their receiver, so only fields need this.
// Two-level member access: the outer selector's operand is itself a selector,
// which the single-level qualifier pattern cannot see.
var goScopeRules = ScopeRules{
	Scopes: goScopeQuery,
}
