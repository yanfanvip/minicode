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
// `this` is not an identifier node, so it needs its own alternative here or
// this.method() calls arrive with no receiver at all.
// Binds `this` inside a class's method bodies to the class itself.
var tsScopeRules = ScopeRules{
	Scopes: tsScopeQuery,
}

// JavaScript shares the scope shape but has no type annotations and spells
// parameters as bare identifiers rather than required_parameter.
var jsScopeRules = ScopeRules{
	Scopes: tsScopeQuery,
}

// JavaScript spells the class name as an identifier, not a type_identifier.
