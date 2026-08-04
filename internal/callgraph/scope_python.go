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
const pythonLocalsQuery = `
(assignment
  left: (identifier) @local.name
  right: (call function: (identifier) @local.type))

(assignment
  left: (identifier) @local.name
  type: (type (identifier) @local.type))

(assignment left: (identifier) @local.name)

(function_definition
  parameters: (parameters (identifier) @local.name)
  body: (block) @local.scope)

(function_definition
  parameters: (parameters
    (typed_parameter (identifier) @local.name type: (type (identifier) @local.type)))
  body: (block) @local.scope)

(for_statement left: (identifier) @local.name)
(with_item value: (as_pattern alias: (as_pattern_target (identifier) @local.name)))
`

const pythonQualifiedQuery = `
(call
  function: (attribute
    object: (identifier) @qual.receiver
    attribute: (identifier) @qual.name)) @qual.call
`

const pythonRefsQuery = `
(argument_list (identifier) @ref.name)
(assignment right: (identifier) @ref.name)
(return_statement (identifier) @ref.name)
(binary_operator left: (identifier) @ref.name)
(binary_operator right: (identifier) @ref.name)
(attribute object: (identifier) @ref.name)
`

const pythonImportsQuery = `
(import_statement name: (dotted_name) @import.path)
(import_statement name: (aliased_import name: (dotted_name) @import.path alias: (identifier) @import.alias))
(import_from_statement module_name: (dotted_name) @import.path)
`

// `self` is an ordinary parameter syntactically, so without this it binds as an
// untyped local and every self.method() call becomes unattributable.
const pythonSelfQuery = `
(class_definition
  name: (identifier) @self.type
  body: (block
    (function_definition body: (block) @self.scope)))

(class_definition
  name: (identifier) @self.type
  body: (block
    (decorated_definition
      definition: (function_definition body: (block) @self.scope))))
`

const pythonWritesQuery = `
(assignment left: (identifier) @write.name)
(assignment left: (attribute attribute: (identifier) @write.name))
(augmented_assignment left: (identifier) @write.name)
`

const pythonMembersQuery = `
(class_definition
  name: (identifier) @member.owner
  body: (block (function_definition name: (identifier) @member.name)))
(class_definition
  name: (identifier) @member.owner
  body: (block (decorated_definition
    definition: (function_definition name: (identifier) @member.name))))
`

const pythonChainsQuery = `
(attribute
  object: (attribute
    object: (identifier) @chain.root
    attribute: (identifier) @chain.mid)
  attribute: (identifier) @chain.name)
`

var pythonScopeRules = ScopeRules{
	Scopes:       pythonScopeQuery,
	Locals:       pythonLocalsQuery,
	Refs:         pythonRefsQuery,
	Qualified:    pythonQualifiedQuery,
	Imports:      pythonImportsQuery,
	Writes:       pythonWritesQuery,
	Members:      pythonMembersQuery,
	Chains:       pythonChainsQuery,
	SelfBindings: pythonSelfQuery,
	SelfName:     "self",
}
