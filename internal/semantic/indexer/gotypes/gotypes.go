// Package gotypes indexes Go code using Go's own type checker.
//
// tree-sitter can only approximate: it reads syntax, so a receiver's type, an
// interface's method set and a chained field access are all inferred from names.
// go/packages gives the real answers for Go, which is why this backend overrides
// the baseline for the files it covers rather than merging with it.
//
// It is optional by construction. Type checking needs the go toolchain and the
// module's dependencies to be resolvable; where either is missing, or the project
// does not compile, this returns what it managed plus a reason, and the caller
// keeps the tree-sitter facts for everything it did not cover. Partial precision
// is useful; a hard failure that loses the baseline is not.
package gotypes

import (
	"context"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
)

// Availability reports whether this backend can run for a directory.
type Availability struct {
	OK bool
	// Reason explains a negative result in terms the user can act on.
	Reason string
}

// Available probes for the go toolchain and a module root. Both are runtime
// facts, not build-time ones: the same binary may be precise on one machine and
// baseline-only on another, and the difference has to be discoverable.
func Available(dir string) Availability {
	if _, err := exec.LookPath("go"); err != nil {
		return Availability{Reason: "go 未在 PATH 中，无法进行类型检查"}
	}
	if !hasGoMod(dir) {
		return Availability{Reason: "未找到 go.mod，无法确定模块边界"}
	}
	return Availability{OK: true}
}

// hasGoMod walks up from dir looking for a module root.
func hasGoMod(dir string) bool {
	for d := dir; ; {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return true
		}
		parent := filepath.Dir(d)
		if parent == d {
			return false
		}
		d = parent
	}
}

// Symbol is a definition with its real type.
type Symbol struct {
	Package       string
	Name          string
	Kind          string
	FilePath      string
	Line          int
	EndLine       int
	Signature     string
	Doc           string
	TypeRef       string
	Exported      bool
	StartByte     int
	EndByte       int
	QualifiedName string
}

// Reference is a resolved occurrence: both ends are known objects, not names.
type Reference struct {
	FromPackage string
	FromSymbol  string
	ToPackage   string
	ToSymbol    string
	FilePath    string
	Line        int
	StartByte   int
	EndByte     int
	IsCall      bool
	IsWrite     bool
}

// Implementation is an exact interface satisfaction, decided by method sets rather
// than by matching method names.
type Implementation struct {
	TypePackage  string
	TypeName     string
	IfacePackage string
	IfaceName    string
}

// Result is what the backend managed to extract.
type Result struct {
	Symbols         []Symbol
	References      []Reference
	Implementations []Implementation
	// Files lists the Go files this result covers, which is exactly the set the
	// caller should replace.
	Files []string
	// Degraded means some packages failed to load or type-check, so coverage is
	// incomplete. The result is still usable for what it does contain.
	Degraded bool
	Errors   []string
}

// Index type-checks the module rooted at dir and extracts symbols, references and
// interface satisfaction.
func Index(ctx context.Context, dir string) (*Result, error) {
	cfg := &packages.Config{
		Context: ctx,
		Dir:     dir,
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax |
			packages.NeedTypes | packages.NeedTypesInfo | packages.NeedDeps |
			packages.NeedImports,
		// Tests are loaded so that references from tests count as real uses, the
		// same reason the baseline indexes _test.go files.
		Tests: true,
	}
	pkgs, err := packages.Load(cfg, "./...")
	if err != nil {
		return nil, fmt.Errorf("load packages: %w", err)
	}

	res := &Result{}
	fileSet := map[string]struct{}{}
	// Interfaces are collected first so satisfaction can be decided once all
	// named types are known.
	var ifaces []namedIface
	var named []namedType
	// With Tests enabled a package is visited as itself, as pkg.test and as the
	// external test package, so every fact would otherwise be recorded several
	// times. Dedup on identity rather than trying to pick one variant, since each
	// contributes references the others do not.
	seenSym := map[string]struct{}{}
	seenRef := map[string]struct{}{}
	seenType := map[string]struct{}{}

	packages.Visit(pkgs, nil, func(p *packages.Package) {
		if len(p.Errors) > 0 {
			res.Degraded = true
			for _, e := range p.Errors {
				if len(res.Errors) < 20 {
					res.Errors = append(res.Errors, e.Error())
				}
			}
		}
		// Only walk packages inside the workspace; dependencies are needed for
		// type resolution but are not ours to index.
		if p.Types == nil || p.TypesInfo == nil || !ownsFiles(dir, p) {
			return
		}
		collectPackage(dir, p, res, fileSet, &ifaces, &named, seenSym, seenRef, seenType)
	})

	res.Implementations = matchImplementations(named, ifaces)

	for f := range fileSet {
		res.Files = append(res.Files, f)
	}
	sort.Strings(res.Files)

	if len(res.Symbols) == 0 && res.Degraded {
		return res, fmt.Errorf("类型检查未产出任何符号；前几条错误：%s",
			strings.Join(firstN(res.Errors, 3), "; "))
	}
	return res, nil
}

type namedIface struct {
	pkg, name string
	iface     *types.Interface
}

type namedType struct {
	pkg, name string
	typ       types.Type
}

// ownsFiles reports whether a package's files live under dir, which is how a
// workspace package is told apart from a dependency.
func ownsFiles(dir string, p *packages.Package) bool {
	for _, f := range p.GoFiles {
		if rel, err := filepath.Rel(dir, f); err == nil && !strings.HasPrefix(rel, "..") {
			return true
		}
	}
	return false
}

func collectPackage(dir string, p *packages.Package, res *Result, fileSet map[string]struct{},
	ifaces *[]namedIface, named *[]namedType,
	seenSym, seenRef, seenType map[string]struct{}) {

	pkgName := p.Name
	if pkgName == "" {
		pkgName = filepath.Base(p.PkgPath)
	}

	rel := func(pos token.Pos) (string, int, bool) {
		if !pos.IsValid() {
			return "", 0, false
		}
		pp := p.Fset.Position(pos)
		r, err := filepath.Rel(dir, pp.Filename)
		if err != nil || strings.HasPrefix(r, "..") {
			return "", 0, false
		}
		return filepath.ToSlash(r), pp.Line, true
	}

	// Definitions. types.Info.Defs is authoritative: every entry is a real
	// declaration with a resolved type.
	for ident, obj := range p.TypesInfo.Defs {
		if obj == nil || ident.Name == "_" {
			continue
		}
		file, line, ok := rel(ident.Pos())
		if !ok {
			continue
		}
		if isLocal(obj) {
			continue // locals are declarations but not workspace symbols
		}
		name := qualifiedObjectName(obj)
		if name == "" {
			continue
		}
		symKey := strings.Join([]string{pkgName, name, file, itoa(line)}, "|")
		if _, dup := seenSym[symKey]; dup {
			continue
		}
		seenSym[symKey] = struct{}{}
		fileSet[file] = struct{}{}
		endLine := line
		if e, _, ok2 := rel(obj.Pos()); ok2 && e == file {
			endLine = line
		}
		res.Symbols = append(res.Symbols, Symbol{
			Package:       pkgName,
			Name:          name,
			Kind:          kindOf(obj),
			FilePath:      file,
			Line:          line,
			EndLine:       endLine,
			Signature:     truncate(types.ObjectString(obj, types.RelativeTo(p.Types)), 200),
			TypeRef:       baseTypeName(obj.Type()),
			Exported:      obj.Exported(),
			QualifiedName: pkgName + "." + name,
		})

		// Remember named types and interfaces for exact satisfaction matching.
		if tn, isType := obj.(*types.TypeName); isType {
			typeKey := pkgName + "|" + name
			if _, dup := seenType[typeKey]; dup {
				continue
			}
			seenType[typeKey] = struct{}{}
			if it, isIface := tn.Type().Underlying().(*types.Interface); isIface {
				if it.NumMethods() > 0 {
					*ifaces = append(*ifaces, namedIface{pkgName, name, it})
				}
			} else {
				*named = append(*named, namedType{pkgName, name, tn.Type()})
			}
		}
	}

	// References. types.Info.Uses resolves each identifier to the object it
	// denotes, so there is no name guessing at all.
	writes := writeTargets(p)
	for ident, obj := range p.TypesInfo.Uses {
		if obj == nil {
			continue
		}
		file, line, ok := rel(ident.Pos())
		if !ok {
			continue
		}
		toName := qualifiedObjectName(obj)
		if toName == "" || isLocal(obj) {
			continue
		}
		enclosing := enclosingSymbol(p, ident.Pos())
		if enclosing == "" {
			continue
		}
		toPkg := pkgName
		if obj.Pkg() != nil {
			toPkg = obj.Pkg().Name()
		}
		pp := p.Fset.Position(ident.Pos())
		refKey := strings.Join([]string{file, itoa(pp.Offset), toPkg, toName}, "|")
		if _, dup := seenRef[refKey]; dup {
			continue
		}
		seenRef[refKey] = struct{}{}
		_, isWrite := writes[ident]
		res.References = append(res.References, Reference{
			FromPackage: pkgName,
			FromSymbol:  enclosing,
			ToPackage:   toPkg,
			ToSymbol:    toName,
			FilePath:    file,
			Line:        line,
			StartByte:   pp.Offset,
			EndByte:     pp.Offset + len(ident.Name),
			IsCall:      isCallTarget(p, ident),
			IsWrite:     isWrite,
		})
	}
}

// matchImplementations decides satisfaction with types.Implements, so an interface
// is matched by its method set rather than by method names coinciding.
func matchImplementations(named []namedType, ifaces []namedIface) []Implementation {
	var out []Implementation
	for _, n := range named {
		for _, i := range ifaces {
			if n.pkg == i.pkg && n.name == i.name {
				continue
			}
			if types.Implements(n.typ, i.iface) || types.Implements(types.NewPointer(n.typ), i.iface) {
				out = append(out, Implementation{
					TypePackage: n.pkg, TypeName: n.name,
					IfacePackage: i.pkg, IfaceName: i.name,
				})
			}
		}
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].TypeName != out[b].TypeName {
			return out[a].TypeName < out[b].TypeName
		}
		return out[a].IfaceName < out[b].IfaceName
	})
	return out
}

// writeTargets collects identifiers on the left of an assignment, so reads and
// writes can be told apart from the syntax tree with the types already resolved.
func writeTargets(p *packages.Package) map[*ast.Ident]struct{} {
	out := map[*ast.Ident]struct{}{}
	mark := func(e ast.Expr) {
		switch v := e.(type) {
		case *ast.Ident:
			out[v] = struct{}{}
		case *ast.SelectorExpr:
			out[v.Sel] = struct{}{}
		}
	}
	for _, f := range p.Syntax {
		ast.Inspect(f, func(n ast.Node) bool {
			switch v := n.(type) {
			case *ast.AssignStmt:
				for _, lhs := range v.Lhs {
					mark(lhs)
				}
			case *ast.IncDecStmt:
				mark(v.X)
			}
			return true
		})
	}
	return out
}

// isCallTarget reports whether an identifier is the function being called.
func isCallTarget(p *packages.Package, ident *ast.Ident) bool {
	for _, f := range p.Syntax {
		if ident.Pos() < f.Pos() || ident.Pos() > f.End() {
			continue
		}
		found := false
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			switch fn := call.Fun.(type) {
			case *ast.Ident:
				if fn == ident {
					found = true
				}
			case *ast.SelectorExpr:
				if fn.Sel == ident {
					found = true
				}
			}
			return !found
		})
		return found
	}
	return false
}

// enclosingSymbol names the declaration containing a position, which is the
// referring side of a reference.
//
// Package-level initializers count. A registry built as
// `var ChatAgent = Agent{System: ... + helper() + ...}` calls helper from no
// function at all, and attributing those references to nothing dropped them
// entirely — which then reported the helper as unreferenced with high confidence.
func enclosingSymbol(p *packages.Package, pos token.Pos) string {
	for _, f := range p.Syntax {
		if pos < f.Pos() || pos > f.End() {
			continue
		}
		for _, decl := range f.Decls {
			if pos < decl.Pos() || pos > decl.End() {
				continue
			}
			switch d := decl.(type) {
			case *ast.FuncDecl:
				name := d.Name.Name
				if d.Recv != nil && len(d.Recv.List) > 0 {
					if recv := receiverTypeName(d.Recv.List[0].Type); recv != "" {
						name = recv + "." + name
					}
				}
				return name
			case *ast.GenDecl:
				// A var or const block: attribute the reference to the specific
				// name being initialised.
				for _, spec := range d.Specs {
					vs, ok := spec.(*ast.ValueSpec)
					if !ok || pos < vs.Pos() || pos > vs.End() {
						continue
					}
					for _, n := range vs.Names {
						if n.Name != "_" {
							return n.Name
						}
					}
				}
			}
			return ""
		}
		return ""
	}
	return ""
}

func receiverTypeName(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.Ident:
		return v.Name
	case *ast.StarExpr:
		return receiverTypeName(v.X)
	case *ast.IndexExpr:
		return receiverTypeName(v.X)
	case *ast.IndexListExpr:
		return receiverTypeName(v.X)
	}
	return ""
}

// qualifiedObjectName gives a method or field its owning type, matching the shape
// the baseline already stores (Store.Save).
func qualifiedObjectName(obj types.Object) string {
	switch o := obj.(type) {
	case *types.Func:
		sig, ok := o.Type().(*types.Signature)
		if ok && sig.Recv() != nil {
			if recv := baseTypeName(sig.Recv().Type()); recv != "" {
				return recv + "." + o.Name()
			}
		}
		return o.Name()
	case *types.Var:
		if o.IsField() {
			// A field's owner is not reachable from the object itself; the baseline
			// qualification is preserved by the syntax pass, so leave it bare here
			// rather than inventing a name.
			return o.Name()
		}
		return o.Name()
	case *types.TypeName, *types.Const:
		return obj.Name()
	}
	return ""
}

func isLocal(obj types.Object) bool {
	if obj.Pkg() == nil {
		return false // builtins and universe scope
	}
	switch o := obj.(type) {
	case *types.Var:
		if o.IsField() {
			return false
		}
		// A variable whose parent scope is not the package scope is a local.
		return o.Parent() != nil && o.Parent() != obj.Pkg().Scope()
	case *types.Const:
		return o.Parent() != nil && o.Parent() != obj.Pkg().Scope()
	case *types.Func:
		sig, ok := o.Type().(*types.Signature)
		if ok && sig.Recv() != nil {
			return false
		}
		return o.Parent() != nil && o.Parent() != obj.Pkg().Scope()
	}
	return false
}

func kindOf(obj types.Object) string {
	switch o := obj.(type) {
	case *types.Func:
		if sig, ok := o.Type().(*types.Signature); ok && sig.Recv() != nil {
			return "method"
		}
		return "function"
	case *types.TypeName:
		if _, isIface := o.Type().Underlying().(*types.Interface); isIface {
			return "interface"
		}
		return "type"
	case *types.Const:
		return "const"
	case *types.Var:
		return "variable"
	}
	return "variable"
}

// baseTypeName strips pointers, slices and generic arguments down to the named
// type, matching what the baseline stores in TypeRef.
func baseTypeName(t types.Type) string {
	switch v := t.(type) {
	case *types.Pointer:
		return baseTypeName(v.Elem())
	case *types.Slice:
		return baseTypeName(v.Elem())
	case *types.Array:
		return baseTypeName(v.Elem())
	case *types.Named:
		return v.Obj().Name()
	case *types.Signature:
		return ""
	}
	return ""
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

func itoa(n int) string {
	return strconv.Itoa(n)
}

func firstN(list []string, n int) []string {
	if len(list) <= n {
		return list
	}
	return list[:n]
}
