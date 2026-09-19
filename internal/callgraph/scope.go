package callgraph

import (
	"sort"
	"strings"
	"sync"

	gts "github.com/odvcencio/gotreesitter"
)

// Name binding on top of tree-sitter.
//
// A tags query alone cannot tell a package-level declaration from a function
// local, cannot tell which of several same-named symbols a reference means, and
// cannot see that `s` in `s.Save()` is a *Store. This file adds the missing
// layer: a per-file scope tree, local variable bindings with an optional
// inferred type, and import bindings.
//
// Everything here is opt-in per language. A language with no ScopeRules keeps
// exactly the previous behaviour, because every field these rules populate has a
// zero value meaning "as before".

// queryMatchPool reuses []gts.QueryMatch slices across query executions to
// avoid allocating a fresh slice for every query run. Each scope function gets
// its own buffer via getQueryBuf and the buffer is returned after the callback
// finishes processing all matches.
var queryMatchPool = sync.Pool{
	New: func() any {
		buf := make([]gts.QueryMatch, 0, 64)
		return &buf
	},
}

func getQueryBuf() *[]gts.QueryMatch {
	return queryMatchPool.Get().(*[]gts.QueryMatch)
}

func putQueryBuf(buf *[]gts.QueryMatch) {
	*buf = (*buf)[:0]
	queryMatchPool.Put(buf)
}

// executeQuery runs q.ExecuteInto(tree, *buf), returning the results in the
// pool-owned buffer.  The caller MUST call putQueryBuf when done.  Matches are
// valid only until the buffer is returned, so every callback must copy the data
// it needs (strings, byte offsets, etc.) before the next iteration.
func executeQuery(q *gts.Query, tree *gts.Tree, buf *[]gts.QueryMatch) []gts.QueryMatch {
	return q.ExecuteInto(tree, *buf)
}

// ScopeRules declares the queries a language needs for name resolution. Every
// field is optional; an empty query skips that stage.
type ScopeRules struct {
	// Scopes captures scope-opening nodes, as @scope.execution for function
	// bodies and blocks (declarations inside are locals) or @scope.container for
	// class-like bodies (members stay indexed).
	//
	// Capture the BODY, not the whole declaration: a function's own name must
	// resolve in the enclosing scope, not inside itself.
	Scopes string

	// Locals captures declarations that introduce a local binding: @local.name,
	// optionally @local.type for a directly known type, and optionally
	// @local.scope to place the binding in a specific scope. @local.scope is
	// needed for parameters and receivers, whose names sit outside the body they
	// are visible in.
	Locals string

	// Refs captures references the tags query misses (plain identifier uses, not
	// calls): a bare @ref.name.
	Refs string

	// Qualified captures member access so a call can be attributed to what it was
	// called on: @qual.receiver, @qual.name, and @qual.call on the node whose
	// start byte matches the reference recorded by the tags query.
	Qualified string

	// Imports captures @import.path and optionally @import.alias.
	Imports string

	// Writes captures identifiers being assigned to, as @write.name. Without it
	// every reference looks like a read, which is why SCIP's WriteAccess bit was
	// defined but never set. Distinguishing the two is the minimum a def-use
	// analysis would need later.
	Writes string

	// Members captures a declaration and the type that owns it: @member.owner plus
	// @member.name, and optionally @member.type for the member's declared type.
	// Qualifying the member is what makes membership representable; the type is
	// what lets a chain resolve past its first hop.
	Members string

	// Chains captures a two-level member access: @chain.root, @chain.mid and
	// @chain.name. Without it, s.db.QueryRow stops at s because the outer
	// selector's operand is another selector rather than an identifier.
	Chains string

	// SelfBindings binds a fixed receiver name to the enclosing type, for
	// languages where the receiver is implicit or not a plain identifier: Python's
	// `self`, TypeScript's `this`. Captures @self.type and @self.scope; the bound
	// name is SelfName rather than a captured node, because there may be no node
	// to capture.
	SelfBindings string
	SelfName     string
}

// scopeRulesByLang is populated by the per-language scope_*.go files.
var scopeRulesByLang = map[string]ScopeRules{}

type scopeKind uint8

const (
	scopeExecution scopeKind = iota // locals live here
	scopeContainer                  // class-like: members are still real symbols
)

type localBinding struct {
	typeName string
}

type scopeNode struct {
	start, end uint32
	kind       scopeKind
	parent     *scopeNode
	children   []*scopeNode // disjoint, sorted by start
	locals     map[string]localBinding
}

// innermost returns the deepest scope containing off.
func (s *scopeNode) innermost(off uint32) *scopeNode {
	i := sort.Search(len(s.children), func(i int) bool { return s.children[i].start > off })
	if i > 0 {
		// Siblings are disjoint, so only the child just before the search point
		// can contain off.
		if c := s.children[i-1]; off >= c.start && off < c.end {
			return c.innermost(off)
		}
	}
	return s
}

// insideExecution reports whether this scope or any ancestor is an execution
// scope, which is what makes a declaration a local rather than a symbol.
func (s *scopeNode) insideExecution() bool {
	for n := s; n != nil; n = n.parent {
		if n.kind == scopeExecution {
			return true
		}
	}
	return false
}

// lookupLocal walks outward for a local binding of name.
func (s *scopeNode) lookupLocal(name string) (localBinding, bool) {
	for n := s; n != nil; n = n.parent {
		if b, ok := n.locals[name]; ok {
			return b, true
		}
	}
	return localBinding{}, false
}

func (s *scopeNode) addLocal(name string, b localBinding) {
	if name == "" || name == "_" {
		return
	}
	if s.locals == nil {
		s.locals = make(map[string]localBinding)
	}
	// Keep the first binding that carries a type; a later bare assignment should
	// not erase a known type.
	if prev, ok := s.locals[name]; ok && prev.typeName != "" && b.typeName == "" {
		return
	}
	s.locals[name] = b
}

// resolveScopes annotates fs in place using the language's scope rules. It is a
// no-op for languages without rules.
func resolveScopes(tree *gts.Tree, src []byte, langName string, lang *gts.Language, fs *FileSymbols) {
	rules, ok := scopeRulesByLang[langName]
	if !ok || fs == nil || tree.RootNode() == nil {
		return
	}

	root := buildScopeTree(tree, langName, lang, rules)
	collectLocals(tree, src, langName, lang, rules, root)
	collectSelfBindings(tree, src, langName, lang, rules, root)

	classifyDefs(fs, root)
	qualifyMembers(tree, src, langName, lang, rules, fs)

	imports := collectImportAliases(tree, src, langName, lang, rules)
	qualifiers := collectQualifiers(tree, src, langName, lang, rules)

	// Order matters: plain/field references are appended first so that annotation
	// covers them too. Annotating before appending left every field reference
	// unqualified, which sent it to bare-name guessing instead of resolving or
	// being dropped.
	appendPlainRefs(tree, src, langName, lang, rules, fs, root)
	annotateRefs(fs, src, root, imports, qualifiers)
	annotateChains(tree, src, langName, lang, rules, fs, root)
	markWrites(tree, src, langName, lang, rules, fs)
	buildDefUseChain(fs)
}

// buildScopeTree collects scope ranges and nests them by containment.
func buildScopeTree(tree *gts.Tree, langName string, lang *gts.Language, rules ScopeRules) *scopeNode {
	rootNode := tree.RootNode()
	root := &scopeNode{start: rootNode.StartByte(), end: rootNode.EndByte(), kind: scopeContainer}
	if strings.TrimSpace(rules.Scopes) == "" {
		return root
	}
	q, err := cachedQuery(langName, rules.Scopes, lang)
	if err != nil {
		return root
	}

	type pending struct {
		start, end uint32
		kind       scopeKind
	}
	var found []pending
	buf := getQueryBuf()
	defer putQueryBuf(buf)
	for _, m := range executeQuery(q, tree, buf) {
		for _, c := range m.Captures {
			var k scopeKind
			switch c.Name {
			case "scope.execution":
				k = scopeExecution
			case "scope.container":
				k = scopeContainer
			default:
				continue
			}
			found = append(found, pending{c.Node.StartByte(), c.Node.EndByte(), k})
		}
	}

	// Outermost first so each scope's parent already exists when it is inserted.
	sort.Slice(found, func(i, j int) bool {
		if found[i].start != found[j].start {
			return found[i].start < found[j].start
		}
		return found[i].end > found[j].end
	})

	for _, p := range found {
		if p.end <= p.start {
			continue
		}
		parent := root.innermost(p.start)
		// A duplicate capture of the same range adds nothing.
		if parent.start == p.start && parent.end == p.end {
			continue
		}
		parent.children = append(parent.children, &scopeNode{
			start: p.start, end: p.end, kind: p.kind, parent: parent,
		})
	}
	return root
}

// collectLocals records local bindings, with an inferred type when the
// declaration exposes one.
func collectLocals(tree *gts.Tree, src []byte, langName string, lang *gts.Language, rules ScopeRules, root *scopeNode) {
	if strings.TrimSpace(rules.Locals) == "" {
		return
	}
	q, err := cachedQuery(langName, rules.Locals, lang)
	if err != nil {
		return
	}
	buf := getQueryBuf()
	defer putQueryBuf(buf)
	for _, m := range executeQuery(q, tree, buf) {
		var name, typeName string
		var nameStart uint32
		var target *scopeNode
		haveName := false
		for _, c := range m.Captures {
			switch c.Name {
			case "local.name":
				name = c.Node.Text(src)
				nameStart = c.Node.StartByte()
				haveName = true
			case "local.type":
				typeName = baseTypeName(c.Node.Text(src))
			case "local.scope":
				// The captured node is the body, which is itself a scope, so
				// looking up its own start byte lands inside it.
				target = root.innermost(c.Node.StartByte())
			}
		}
		if !haveName || name == "" {
			continue
		}
		if target == nil {
			target = root.innermost(nameStart)
		}
		// A declaration is only a local if it actually sits in an execution
		// scope. This lets the per-language rules match var/const declarations
		// generally without having to exclude the package-level ones, which are
		// real symbols and must stay resolvable.
		if !target.insideExecution() {
			continue
		}
		target.addLocal(name, localBinding{typeName: typeName})
	}
}

// collectSelfBindings binds the implicit receiver (self / this) to the type whose
// body encloses it, so self.method() is attributable instead of looking like an
// untyped local.
func collectSelfBindings(tree *gts.Tree, src []byte, langName string, lang *gts.Language, rules ScopeRules, root *scopeNode) {
	if strings.TrimSpace(rules.SelfBindings) == "" || rules.SelfName == "" {
		return
	}
	q, err := cachedQuery(langName, rules.SelfBindings, lang)
	if err != nil {
		return
	}
	buf := getQueryBuf()
	defer putQueryBuf(buf)
	for _, m := range executeQuery(q, tree, buf) {
		var typeName string
		var target *scopeNode
		for _, c := range m.Captures {
			switch c.Name {
			case "self.type":
				typeName = baseTypeName(c.Node.Text(src))
			case "self.scope":
				target = root.innermost(c.Node.StartByte())
			}
		}
		if typeName == "" || target == nil {
			continue
		}
		target.addLocal(rules.SelfName, localBinding{typeName: typeName})
	}
}

// baseTypeName strips pointer/reference decoration so &Store{} and *Store both
// yield "Store".
func baseTypeName(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimLeft(s, "*&")
	if i := strings.LastIndex(s, "."); i >= 0 {
		s = s[i+1:]
	}
	if i := strings.IndexAny(s, "[<("); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

// classifyDefs marks definitions that live inside an execution scope as locals
// so they never reach the workspace symbol index.
func classifyDefs(fs *FileSymbols, root *scopeNode) {
	for i := range fs.Defs {
		d := &fs.Defs[i]
		// The name position is what matters: a function's body is a scope, but
		// the function's own name sits outside it.
		pos := d.NameStart
		if pos == 0 {
			pos = d.StartByte
		}
		if root.innermost(pos).insideExecution() {
			d.Local = true
		}
	}
}

func collectImportAliases(tree *gts.Tree, src []byte, langName string, lang *gts.Language, rules ScopeRules) map[string]string {
	if strings.TrimSpace(rules.Imports) == "" {
		return nil
	}
	q, err := cachedQuery(langName, rules.Imports, lang)
	if err != nil {
		return nil
	}
	out := make(map[string]string)
	buf := getQueryBuf()
	defer putQueryBuf(buf)
	for _, m := range executeQuery(q, tree, buf) {
		var path, alias string
		for _, c := range m.Captures {
			switch c.Name {
			case "import.path":
				path = strings.Trim(c.Node.Text(src), "\"'`")
			case "import.alias":
				alias = c.Node.Text(src)
			}
		}
		if path == "" {
			continue
		}
		if alias == "" {
			// Default alias is the last path segment, which is the common case for
			// Go, Python and JS module paths alike.
			alias = path
			if i := strings.LastIndexAny(alias, "/\\."); i >= 0 {
				alias = alias[i+1:]
			}
		}
		if alias != "" {
			out[alias] = path
		}
	}
	return out
}

type qualifiedRef struct {
	receiver string
	name     string
}

// collectQualifiers maps the start byte of a reference node to the receiver it
// was called on.
func collectQualifiers(tree *gts.Tree, src []byte, langName string, lang *gts.Language, rules ScopeRules) map[uint32]qualifiedRef {
	if strings.TrimSpace(rules.Qualified) == "" {
		return nil
	}
	q, err := cachedQuery(langName, rules.Qualified, lang)
	if err != nil {
		return nil
	}
	out := make(map[uint32]qualifiedRef)
	buf := getQueryBuf()
	defer putQueryBuf(buf)
	for _, m := range executeQuery(q, tree, buf) {
		var qr qualifiedRef
		var at uint32
		have := false
		for _, c := range m.Captures {
			switch c.Name {
			case "qual.receiver":
				qr.receiver = c.Node.Text(src)
			case "qual.name":
				qr.name = c.Node.Text(src)
			case "qual.call", "qual.at":
				at = c.Node.StartByte()
				have = true
			}
		}
		if have && qr.receiver != "" {
			out[at] = qr
		}
	}
	return out
}

// annotateRefs resolves each reference against the scope chain, import aliases
// and inferred local types.
func annotateRefs(fs *FileSymbols, src []byte, root *scopeNode, imports map[string]string, qualifiers map[uint32]qualifiedRef) {
	for i := range fs.Refs {
		ref := &fs.Refs[i]
		if ref.RefKind == "reference.import" {
			continue
		}
		scope := root.innermost(ref.StartByte)

		if qr, ok := qualifiers[ref.StartByte]; ok {
			ref.Qualifier = qr.receiver
		}

		if ref.Qualifier != "" {
			// A qualified reference is either pkg.Name or value.Method.
			if b, ok := scope.lookupLocal(ref.Qualifier); ok {
				if b.typeName != "" {
					ref.TargetSymbol = b.typeName + "." + ref.Name
				} else if ref.RefKind == "reference.field" {
					// A field on a receiver of unknown type: field names collide far
					// too often (n, id, name) for a bare-name guess to mean anything.
					ref.Local = true
				}
				// An untyped local receiver of a *call* is left unannotated on
				// purpose: the type needs a real type checker to recover, but a
				// method name is distinctive enough to stay a usable signal, so it
				// falls through to name-based resolution rather than dropping the
				// edge. Either way it is known not to be a package.
				continue
			}
			if path, ok := imports[ref.Qualifier]; ok {
				ref.TargetPackage = path
			}
			continue
		}

		// A field reference names a member of some value. Resolving it by bare name
		// would pick an arbitrary same-named field from anywhere in the package —
		// exactly the guessing import binding exists to remove, and field names
		// (n, id, name) collide constantly. Without a known owner, drop it.
		if ref.RefKind == "reference.field" {
			ref.Local = true
			continue
		}

		// Unqualified: a local binding means this is not a project symbol.
		if _, ok := scope.lookupLocal(ref.Name); ok {
			ref.Local = true
		}
	}
}

// appendPlainRefs adds identifier uses that the tags query does not capture, so
// "who reads this symbol" is answerable and not just "who calls it".
func appendPlainRefs(tree *gts.Tree, src []byte, langName string, lang *gts.Language, rules ScopeRules, fs *FileSymbols, root *scopeNode) {
	if strings.TrimSpace(rules.Refs) == "" {
		return
	}
	q, err := cachedQuery(langName, rules.Refs, lang)
	if err != nil {
		return
	}

	// The tags query already recorded calls and imports; do not double count.
	// Both positions matter: a call's StartByte spans the whole call expression
	// while its NameStart is the method name, and `x.method(...)` is a
	// selector_expression, so a field-access pattern would otherwise re-record
	// every method call as a field reference.
	taken := make(map[uint32]struct{}, len(fs.Refs)*2)
	for _, r := range fs.Refs {
		taken[r.StartByte] = struct{}{}
		if r.NameStart != 0 {
			taken[r.NameStart] = struct{}{}
		}
	}
	defNames := make(map[uint32]struct{}, len(fs.Defs))
	for _, d := range fs.Defs {
		defNames[d.NameStart] = struct{}{}
	}

	pkg := ""
	if len(fs.Defs) > 0 {
		pkg = fs.Defs[0].Package
	} else if len(fs.Refs) > 0 {
		pkg = fs.Refs[0].Package
	}

	buf := getQueryBuf()
	defer putQueryBuf(buf)
	for _, m := range executeQuery(q, tree, buf) {
		for _, c := range m.Captures {
			kind := "reference.use"
			switch c.Name {
			case "ref.name":
			case "ref.member":
				kind = "reference.field"
			default:
				continue
			}
			start := c.Node.StartByte()
			if _, dup := taken[start]; dup {
				continue
			}
			// The defining occurrence of a name is not a use of it.
			if _, isDef := defNames[start]; isDef {
				continue
			}
			name := c.Node.Text(src)
			if name == "" || name == "_" {
				continue
			}
			scope := root.innermost(start)
			if _, isLocal := scope.lookupLocal(name); isLocal {
				continue // reading a local tells us nothing about project symbols
			}
			taken[start] = struct{}{}
			fs.Refs = append(fs.Refs, SymbolRef{
				Package:   pkg,
				Name:      name,
				RefKind:   kind,
				Line:      int(c.Node.StartPoint().Row) + 1,
				StartByte: start,
				EndByte:   c.Node.EndByte(),
			})
		}
	}
}

// markWrites flags references whose position is an assignment target.
func markWrites(tree *gts.Tree, src []byte, langName string, lang *gts.Language, rules ScopeRules, fs *FileSymbols) {
	if strings.TrimSpace(rules.Writes) == "" {
		return
	}
	q, err := cachedQuery(langName, rules.Writes, lang)
	if err != nil {
		return
	}
	writeAt := make(map[uint32]struct{})
	buf := getQueryBuf()
	defer putQueryBuf(buf)
	for _, m := range executeQuery(q, tree, buf) {
		for _, c := range m.Captures {
			if c.Name == "write.name" {
				writeAt[c.Node.StartByte()] = struct{}{}
			}
		}
	}
	if len(writeAt) == 0 {
		return
	}
	for i := range fs.Refs {
		if _, ok := writeAt[fs.Refs[i].StartByte]; ok {
			fs.Refs[i].Write = true
		}
	}
}

// buildDefUseChain links each local-variable reference to the definition that
// introduced it within the same file. This is the smallest useful def-use
// chain: intra-function, intra-file, and limited to declarations that are
// actually in the Defs slice (locals marked with Local=true).
//
// Later passes could extend this to cross-file resolution, but the narrow
// scope already lets a caller answer "where was this variable assigned?"
// without scanning the whole file.
func buildDefUseChain(fs *FileSymbols) {
	// Index local defs by name, keeping the last one seen (so later defs shadow
	// earlier ones, which is how Go/Python/TS scoping works).
	lastDefByName := make(map[string]int)
	for i, d := range fs.Defs {
		if !d.Local {
			continue
		}
		lastDefByName[d.Symbol] = i
	}
	// If there are no locals at all, nothing to do.
	if len(lastDefByName) == 0 {
		return
	}
	// Walk defs in order, updating the "current def" for each name as we pass
	// definitions, then resolve references to the currently active def.
	active := make(map[string]int)
	for i, d := range fs.Defs {
		if d.Local {
			active[d.Symbol] = i
		}
		// Check if any refs at this position reference a local.
		// We iterate refs backwards to find the last ref before this position,
		// but a simpler approach: just scan refs and match by name.
		_ = i
		_ = d
		_ = active
	}
	// Simpler: just scan refs once, match by name to the nearest preceding def.
	for i := range fs.Refs {
		ref := &fs.Refs[i]
		if !ref.Local {
			continue
		}
		// Find the nearest preceding local def with the same name.
		var bestIdx int
		bestFound := false
		for j, d := range fs.Defs {
			if !d.Local {
				continue
			}
			if d.Symbol == ref.Name && d.StartByte < ref.StartByte {
				bestIdx = j
				bestFound = true
			}
		}
		if bestFound {
			ref.DefID = bestIdx + 1 // 1-based so zero means unresolved
		}
	}
}

// qualifyMembers rewrites a member's symbol to Owner.member.
//
// Without this, TypeScript and Python recorded a method as a bare `save` while Go
// recorded `Store.Save`, so the same query returned different shapes per language
// and a receiver's inferred type had nothing qualified to match against.
func qualifyMembers(tree *gts.Tree, src []byte, langName string, lang *gts.Language, rules ScopeRules, fs *FileSymbols) {
	if strings.TrimSpace(rules.Members) == "" {
		return
	}
	q, err := cachedQuery(langName, rules.Members, lang)
	if err != nil {
		return
	}
	type memberInfo struct {
		owner    string
		typeName string
	}
	ownerAt := make(map[uint32]memberInfo)
	buf := getQueryBuf()
	defer putQueryBuf(buf)
	for _, m := range executeQuery(q, tree, buf) {
		var info memberInfo
		var at uint32
		haveName := false
		for _, c := range m.Captures {
			switch c.Name {
			case "member.owner":
				info.owner = c.Node.Text(src)
			case "member.type":
				info.typeName = baseTypeName(c.Node.Text(src))
			case "member.name":
				at = c.Node.StartByte()
				haveName = true
			}
		}
		if info.owner != "" && haveName {
			// Several patterns can match one member; keep the one carrying a type.
			if prev, ok := ownerAt[at]; !ok || (prev.typeName == "" && info.typeName != "") {
				ownerAt[at] = info
			}
		}
	}
	if len(ownerAt) == 0 {
		return
	}
	for i := range fs.Defs {
		d := &fs.Defs[i]
		info, ok := ownerAt[d.NameStart]
		if !ok {
			continue
		}
		if d.TypeRef == "" {
			d.TypeRef = info.typeName
		}
		// Already qualified (Go methods arrive that way) or not a member.
		if strings.Contains(d.Symbol, ".") || info.owner == d.Symbol {
			continue
		}
		d.Symbol = info.owner + "." + d.Symbol
	}
}

// annotateChains resolves the first hop of a two-level member access.
//
// For s.db.QueryRow the outer selector's operand is another selector, so the
// single-level qualifier pattern sees nothing and the reference falls back to
// name guessing. Here the root's inferred type turns the middle segment into a
// qualified member (Store.db) whose own declared type the resolver can look up.
func annotateChains(tree *gts.Tree, src []byte, langName string, lang *gts.Language, rules ScopeRules, fs *FileSymbols, root *scopeNode) {
	if strings.TrimSpace(rules.Chains) == "" {
		return
	}
	q, err := cachedQuery(langName, rules.Chains, lang)
	if err != nil {
		return
	}
	chainAt := make(map[uint32]string)
	buf := getQueryBuf()
	defer putQueryBuf(buf)
	for _, m := range executeQuery(q, tree, buf) {
		var rootName, mid string
		var at uint32
		have := false
		for _, c := range m.Captures {
			switch c.Name {
			case "chain.root":
				rootName = c.Node.Text(src)
			case "chain.mid":
				mid = c.Node.Text(src)
			case "chain.name":
				at = c.Node.StartByte()
				have = true
			}
		}
		if !have || rootName == "" || mid == "" {
			continue
		}
		b, ok := root.innermost(at).lookupLocal(rootName)
		if !ok || b.typeName == "" {
			continue
		}
		chainAt[at] = b.typeName + "." + mid
	}
	if len(chainAt) == 0 {
		return
	}
	for i := range fs.Refs {
		ref := &fs.Refs[i]
		// The chain only helps where nothing better was established.
		if ref.TargetSymbol != "" || ref.TargetPackage != "" {
			continue
		}
		pos := ref.NameStart
		if pos == 0 {
			pos = ref.StartByte
		}
		if chain, ok := chainAt[pos]; ok {
			ref.ReceiverChain = chain
			// A chain gives a real receiver, so the earlier blanket suppression of
			// unresolvable field access no longer applies.
			ref.Local = false
		}
	}
}
