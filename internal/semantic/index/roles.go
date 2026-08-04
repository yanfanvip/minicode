package semindex

// SCIP-compatible symbol roles and symbol attributes.
//
// SymbolRole values mirror scip.proto exactly so an index can be exported to or
// compared against the wider SCIP ecosystem without remapping. The primary key
// stays (directory, qualified_name); only the roles and relationships are
// borrowed from SCIP, not its symbol-ID scheme.

// SymbolRole is a bitmask describing what an occurrence does with a symbol.
type SymbolRole int

const (
	RoleDefinition  SymbolRole = 1 << 0 // 1
	RoleImport      SymbolRole = 1 << 1 // 2
	RoleWriteAccess SymbolRole = 1 << 2 // 4
	RoleReadAccess  SymbolRole = 1 << 3 // 8
	RoleGenerated   SymbolRole = 1 << 4 // 16
	RoleTest        SymbolRole = 1 << 5 // 32
)

// Has reports whether every bit in want is set.
func (r SymbolRole) Has(want SymbolRole) bool { return r&want == want }

// SymbolFlags records properties that make a symbol unsafe to call dead.
type SymbolFlags int

const (
	// FlagAddressTaken means the symbol was referenced without being called, so
	// it may be invoked indirectly through a variable, callback or registration.
	FlagAddressTaken SymbolFlags = 1 << 0
	// FlagEntryPoint marks roots such as main and init.
	FlagEntryPoint SymbolFlags = 1 << 1
	// FlagTestReferenced means the only references come from test files.
	FlagTestReferenced SymbolFlags = 1 << 2
	// FlagInterfaceMethod means the symbol satisfies an interface method, so it
	// can be reached through dynamic dispatch the index cannot see.
	FlagInterfaceMethod SymbolFlags = 1 << 3
	// FlagTestSymbol means the symbol is declared in test code, so it is indexed
	// for its references but is not workspace API.
	FlagTestSymbol SymbolFlags = 1 << 4
)

func (f SymbolFlags) Has(want SymbolFlags) bool { return f&want == want }

// Relationship kinds stored in symbol_relation.
const (
	RelationImplementation = "implementation"
	RelationTypeDefinition = "type_definition"
)

// Visibility values stored on symbol_index.
const (
	VisibilityExported = "exported"
	VisibilityPrivate  = "private"
)

// SymbolRelation is a SCIP Relationship between two indexed symbols.
type SymbolRelation struct {
	ID        int64
	Directory string
	FromID    int64
	ToID      int64
	Kind      string
	CreatedAt int64
}
