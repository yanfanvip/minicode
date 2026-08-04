package callgraph

import (
	"sort"
	"strings"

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

	imports := collectImportAliases(tree, src, langName, lang, rules)
	qualifiers := collectQualifiers(tree, src, langName, lang, rules)

	annotateRefs(fs, src, root, imports, qualifiers)
	appendPlainRefs(tree, src, langName, lang, rules, fs, root)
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
	for _, m := range q.Execute(tree) {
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
	for _, m := range q.Execute(tree) {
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
	for _, m := range q.Execute(tree) {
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
	for _, m := range q.Execute(tree) {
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
	for _, m := range q.Execute(tree) {
		var qr qualifiedRef
		var at uint32
		have := false
		for _, c := range m.Captures {
			switch c.Name {
			case "qual.receiver":
				qr.receiver = c.Node.Text(src)
			case "qual.name":
				qr.name = c.Node.Text(src)
			case "qual.call":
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
				}
				// An untyped local receiver (x := pkg.NewFoo(); x.Method()) is left
				// unannotated on purpose: the type needs a real type checker to
				// recover, but the member name is still a usable signal, so this
				// falls through to name-based resolution rather than dropping the
				// edge. It is only known not to be a package.
				continue
			}
			if path, ok := imports[ref.Qualifier]; ok {
				ref.TargetPackage = path
			}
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
	taken := make(map[uint32]struct{}, len(fs.Refs))
	for _, r := range fs.Refs {
		taken[r.StartByte] = struct{}{}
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

	for _, m := range q.Execute(tree) {
		for _, c := range m.Captures {
			if c.Name != "ref.name" {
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
				RefKind:   "reference.use",
				Line:      int(c.Node.StartPoint().Row) + 1,
				StartByte: start,
				EndByte:   c.Node.EndByte(),
			})
		}
	}
}
