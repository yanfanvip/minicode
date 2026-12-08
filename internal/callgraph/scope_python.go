package callgraph

func init() {
	scopeRulesByLang["python"] = pythonScopeRules
}

// A class body is a container so methods remain indexed; function bodies are
// execution scopes so their assignments are locals.
const pythonScopeQuery = `
(function_definition body: (block) @scope.execution)
(class_definition body: (block) @scope.container)
(for_statement body: (block) @scope.execution)
(while_statement body: (block) @scope.execution)
(with_statement body: (block) @scope.execution)
`

// `s = Store()` gives s the type Store, which is how s.save() becomes Store.save.
// `self` is an ordinary parameter syntactically, so without this it binds as an
// untyped local and every self.method() call becomes unattributable.
var pythonScopeRules = ScopeRules{
	Scopes: pythonScopeQuery,
}
