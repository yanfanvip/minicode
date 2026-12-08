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
// Qualified member access: obj.method() and obj.field.
// Plain identifier uses — targeted patterns instead of bare (identifier) to
// avoid matching every keyword and builtin name in the file.
// Imports are handled by the tags query.
// Members: class/interface field declarations.
// Chains: two-level selector chains are removed for Java — narrow coverage,
// one extra AST pass per file for marginal resolution benefit.

var javaScopeRules = ScopeRules{
	Scopes: javaScopeQuery,
}
