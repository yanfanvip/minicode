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
// Qualified member access: self.method() and obj.field.
// Plain identifier uses — targeted patterns instead of bare (identifier) to
// avoid matching every keyword and builtin name in the file.
// Imports.
// Members: struct field declarations.
// Chains: two-level selector chains are removed for Rust — narrow coverage,
// one extra AST pass per file for marginal resolution benefit.

var rustScopeRules = ScopeRules{
	Scopes: rustScopeQuery,
}
