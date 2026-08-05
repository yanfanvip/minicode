// Package backend defines the contract every precise language backend produces.
//
// Each backend is a different shape of thing: Go's type checker runs in process,
// Node and Python helpers run as subprocesses, clang is invoked per translation
// unit. What they have in common is the answer, so they all emit this one
// structure and the pipeline has a single merge path.
//
// The JSON tags matter: the Node, Python and clang backends serialise this from
// another language, so the field names are part of the contract rather than an
// implementation detail. A neutral shape was chosen over SCIP because the schema
// here already carries exactly what the index stores (declared types, SCIP role
// bits, implementation relations), and every backend would otherwise need its own
// protobuf translation.
package backend

// Symbol is one definition.
type Symbol struct {
	// Package groups symbols the way the index does. Languages without packages
	// use the directory, matching what the tree-sitter baseline stores.
	Package string `json:"package"`
	// Name is qualified by its owner where there is one: Store.Save, not Save.
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	FilePath  string `json:"filePath"`
	Line      int    `json:"line"`
	EndLine   int    `json:"endLine,omitempty"`
	Signature string `json:"signature,omitempty"`
	Doc       string `json:"doc,omitempty"`
	// TypeRef is the declared type, stripped to its named form. Empty when the
	// backend cannot know it, which is honest rather than a gap to paper over.
	TypeRef  string `json:"typeRef,omitempty"`
	Exported bool   `json:"exported"`
	// TypeParams lists generic type parameters for parameterised types/functions.
	// Each entry is the bare name (T, K, V, etc.). Empty for non-generic symbols.
	TypeParams []string `json:"typeParams,omitempty"`
}

// Reference is a resolved occurrence. Both ends name real declarations; a backend
// that cannot resolve one must omit the reference rather than guess.
type Reference struct {
	FromPackage string `json:"fromPackage"`
	FromSymbol  string `json:"fromSymbol"`
	ToPackage   string `json:"toPackage"`
	ToSymbol    string `json:"toSymbol"`
	FilePath    string `json:"filePath"`
	Line        int    `json:"line"`
	StartByte   int    `json:"startByte,omitempty"`
	EndByte     int    `json:"endByte,omitempty"`
	// IsCall separates invoking a symbol from merely naming it, which is what
	// makes a call graph different from a reference list.
	IsCall bool `json:"isCall"`
	// IsWrite separates assigning to a symbol from reading it.
	IsWrite bool `json:"isWrite"`
}

// Implementation is a type satisfying an interface, decided by the language's own
// rules rather than by matching method names.
type Implementation struct {
	TypePackage  string `json:"typePackage"`
	TypeName     string `json:"typeName"`
	IfacePackage string `json:"ifacePackage"`
	IfaceName    string `json:"ifaceName"`
}

// Result is what a backend managed to extract.
type Result struct {
	Symbols         []Symbol         `json:"symbols"`
	References      []Reference      `json:"references"`
	Implementations []Implementation `json:"implementations,omitempty"`
	// Files lists exactly the files this result covers. The merge replaces facts
	// for these and leaves everything else to the baseline, so an over-broad list
	// silently discards data.
	Files []string `json:"files"`
	// Degraded means coverage is incomplete: some inputs failed to load or
	// type-check. The result is still usable for what it does contain.
	Degraded bool     `json:"degraded"`
	Errors   []string `json:"errors,omitempty"`
	// Language names the backend for logging and provenance.
	Language string `json:"language,omitempty"`
}

// Availability reports whether a backend can run, and why not when it cannot.
type Availability struct {
	OK bool
	// Reason is shown to the user, so it has to name the missing thing.
	Reason string
}
