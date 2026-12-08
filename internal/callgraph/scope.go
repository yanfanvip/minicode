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

// MethodName returns the member part of a possibly qualified symbol, so
// "Store.Save" yields "Save".
func MethodName(symbol string) string {
	if i := strings.LastIndex(symbol, "."); i >= 0 {
		return symbol[i+1:]
	}
	return symbol
}

// ReceiverName returns the type part of a qualified symbol, so "Store.Save"
// yields "Store" and a bare name yields "".
func ReceiverName(symbol string) string {
	if i := strings.LastIndex(symbol, "."); i >= 0 {
		return symbol[:i]
	}
	return ""
}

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

// ScopeRules declares the queries a language needs for classification.
// Only the scope-opening query remains: deep binding (locals, qualifiers,
// imports, members, chains) was trimmed, so a language registers just where
// its scopes are.
type ScopeRules struct {
	// Scopes captures scope-opening nodes, as @scope.execution for function
	// bodies and blocks (declarations inside are locals) or @scope.container for
	// class-like bodies (members stay indexed).
	//
	// Capture the BODY, not the whole declaration: a function's own name must
	// resolve in the enclosing scope, not inside itself.
	Scopes string
}

// scopeRulesByLang is populated by the per-language scope_*.go files.
var scopeRulesByLang = map[string]ScopeRules{}

type scopeKind uint8

const (
	scopeExecution scopeKind = iota // locals live here
	scopeContainer                  // class-like: members are still real symbols
)

type scopeNode struct {
	start, end uint32
	kind       scopeKind
	parent     *scopeNode
	children   []*scopeNode // disjoint, sorted by start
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

// resolveScopes annotates fs in place using the language's scope rules. It is a
// no-op for languages without rules.
//
// Trimmed to the one stage that pays for itself: classifying a declaration as a
// local keeps function-local names out of the workspace symbol index (same-named
// locals in different functions would otherwise collide on (package, name)).
// The deeper binding stages — local type inference, import/qualifier binding,
// member qualification, member chains and plain-use refs — are gone: they cost
// several extra queries per file and mostly bought precision that the
// tree-sitter baseline plus the (opt-in) precise backends already cover.
func resolveScopes(tree *gts.Tree, src []byte, langName string, lang *gts.Language, fs *FileSymbols) {
	rules, ok := scopeRulesByLang[langName]
	if !ok || fs == nil || tree.RootNode() == nil {
		return
	}
	_ = src

	root := buildScopeTree(tree, langName, lang, rules)
	classifyDefs(fs, root)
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
