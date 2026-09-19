package callgraph

import (
	"sort"
	"strings"

	gts "github.com/odvcencio/gotreesitter"
)

// Interface method sets.
//
// Dynamic dispatch is the largest hole in a syntax-derived call graph: a call
// through io.Writer never names the concrete method. Without a type checker the
// best available approximation is structural: collect what each interface
// requires, then treat any type declaring all of those names as a candidate
// implementation. That is unsound in both directions - a coincidental name match
// produces a spurious link, and an embedded interface may be missed - so the
// result is stored as a candidate relationship, never as a certainty.

// interfaceQueriesByLang holds alternatives per language because grammar node
// names differ between tree-sitter versions (method_elem vs method_spec). The
// first query that compiles is used; a query naming an unknown node type fails to
// compile as a whole, so alternation inside one query is not an option.
var interfaceQueriesByLang = map[string][]string{
	"go": {
		`(type_declaration (type_spec
		   name: (type_identifier) @iface.name
		   type: (interface_type (method_elem name: (field_identifier) @iface.method))))`,
		`(type_declaration (type_spec
		   name: (type_identifier) @iface.name
		   type: (interface_type (method_spec name: (field_identifier) @iface.method))))`,
	},
	"typescript": {
		`(interface_declaration
		   name: (type_identifier) @iface.name
		   body: (interface_body (method_signature name: (property_identifier) @iface.method)))`,
		`(interface_declaration
		   name: (type_identifier) @iface.name
		   body: (object_type (method_signature name: (property_identifier) @iface.method)))`,
	},
	"java": {
		`(interface_declaration
		   name: (identifier) @iface.name
		   body: (interface_body (method_signature name: (identifier) @iface.method)))`,
	},
	"rust": {
		`(trait_item
		   name: (type_identifier) @iface.name
		   body: (trait_body (trait_item name: (identifier) @iface.method)))`,
		`(trait_item
		   name: (type_identifier) @iface.name
		   body: (declaration_list (function_signature_item name: (identifier) @iface.method)))`,
	},
}

func init() {
	interfaceQueriesByLang["tsx"] = interfaceQueriesByLang["typescript"]
}

// interfaceQueryFor returns the first query that compiles for this language.
func interfaceQueryFor(langName string, lang *gts.Language) (*gts.Query, bool) {
	for _, q := range interfaceQueriesByLang[langName] {
		if compiled, err := cachedQuery(langName, q, lang); err == nil {
			return compiled, true
		}
	}
	return nil, false
}

// collectInterfaces records each interface's required method names.
func collectInterfaces(tree *gts.Tree, src []byte, langName string, lang *gts.Language, pkg string) []InterfaceDef {
	q, ok := interfaceQueryFor(langName, lang)
	if !ok {
		return nil
	}
	byName := map[string]*InterfaceDef{}
	buf := getQueryBuf()
	defer putQueryBuf(buf)
	for _, m := range executeQuery(q, tree, buf) {
		var name, method string
		var line int
		for _, c := range m.Captures {
			switch c.Name {
			case "iface.name":
				name = c.Node.Text(src)
				line = int(c.Node.StartPoint().Row) + 1
			case "iface.method":
				method = c.Node.Text(src)
			}
		}
		if name == "" || method == "" {
			continue
		}
		def, ok := byName[name]
		if !ok {
			def = &InterfaceDef{Package: pkg, Name: name, Line: line}
			byName[name] = def
		}
		if !containsString(def.Methods, method) {
			def.Methods = append(def.Methods, method)
		}
	}
	out := make([]InterfaceDef, 0, len(byName))
	for _, def := range byName {
		sort.Strings(def.Methods)
		out = append(out, *def)
	}
	// Stable order keeps rebuilds reproducible.
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func containsString(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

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
