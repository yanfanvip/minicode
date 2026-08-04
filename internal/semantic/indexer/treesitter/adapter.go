package treesitter

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/odvcencio/gotreesitter/grammars"
	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	semindex "github.com/prasenjeet-symon/minicode/internal/semantic/index"
)

// Extract delegates to callgraph tree-sitter extractors.
func Extract(absPath, root string) (*callgraph.FileSymbols, string, error) {
	fs, err := callgraph.ExtractFile(absPath, root)
	if err != nil || fs == nil {
		return fs, "", err
	}
	lang := ""
	if entry := grammars.DetectLanguage(absPath); entry != nil {
		lang = entry.Name
	}
	return fs, lang, nil
}

// FileToRecords converts extracted symbols into index records.
func FileToRecords(directory, language string, fs *callgraph.FileSymbols) ([]semindex.SymbolRecord, []semindex.ImportRecord) {
	if fs == nil {
		return nil, nil
	}
	var symbols []semindex.SymbolRecord
	for _, d := range fs.Defs {
		// Function locals are real declarations but not workspace symbols. Indexing
		// them made same-named locals in different functions collide on
		// (package, name) and shadow one another.
		if d.Local {
			continue
		}
		symbols = append(symbols, semindex.SymbolRecord{
			Visibility:    visibilityOf(language, d.Symbol),
			Flags:         symbolFlagsFor(d, fs.RelPath),
			Directory:     directory,
			Language:      language,
			Package:       d.Package,
			Name:          d.Symbol,
			QualifiedName: semindex.QualifiedName(d.Package, d.Symbol),
			Kind:          d.Kind,
			FilePath:      fs.RelPath,
			Line:          d.Line,
			Signature:     d.Signature,
			StartByte:     int(d.StartByte),
			EndByte:       int(d.EndByte),
		})
	}
	var imports []semindex.ImportRecord
	for _, ref := range fs.Refs {
		if ref.RefKind != "reference.import" {
			continue
		}
		path := strings.Trim(ref.Name, `"`)
		if path == "" {
			continue
		}
		alias := filepath.Base(path)
		imports = append(imports, semindex.ImportRecord{
			Directory:  directory,
			FilePath:   fs.RelPath,
			ImportPath: path,
			Alias:      alias,
			Line:       ref.Line,
		})
	}
	return symbols, imports
}

// visibilityOf classifies a symbol's reach. It is a syntactic judgement: Go uses
// capitalisation, while Python and TypeScript conventionally mark internals with
// a leading underscore.
func visibilityOf(language, symbol string) string {
	name := symbol
	// For a qualified method like Store.Save, visibility follows the member.
	if i := strings.LastIndex(name, "."); i >= 0 {
		name = name[i+1:]
	}
	if name == "" {
		return semindex.VisibilityPrivate
	}
	switch language {
	case "go":
		r := rune(name[0])
		if r >= 'A' && r <= 'Z' {
			return semindex.VisibilityExported
		}
		return semindex.VisibilityPrivate
	default:
		if strings.HasPrefix(name, "_") {
			return semindex.VisibilityPrivate
		}
		return semindex.VisibilityExported
	}
}

// entryPointNames are roots that are invoked by a runtime or toolchain rather
// than by code the index can see.
var entryPointNames = map[string]struct{}{
	"main": {}, "init": {}, "TestMain": {},
	"__init__": {}, "__main__": {},
}

func symbolFlagsFor(d callgraph.SymbolDef, relPath string) semindex.SymbolFlags {
	var flags semindex.SymbolFlags
	if callgraph.IsTestPath(relPath) {
		flags |= semindex.FlagTestSymbol
	}
	name := d.Symbol
	if i := strings.LastIndex(name, "."); i >= 0 {
		name = name[i+1:]
	}
	if _, ok := entryPointNames[name]; ok {
		flags |= semindex.FlagEntryPoint
	}
	// Go's testing entry points are discovered by the toolchain, not by callers.
	if strings.HasPrefix(name, "Test") || strings.HasPrefix(name, "Benchmark") || strings.HasPrefix(name, "Fuzz") {
		if callgraph.IsTestPath(relPath) {
			flags |= semindex.FlagEntryPoint
		}
	}
	return flags
}

// ResolutionScope returns the packages and symbol names that resolving fs can
// consult: its own packages, plus every name it references (including the
// trailing segment of qualified names, which the resolver falls back to). A
// symbol map covering this scope resolves fs identically to the full map.
func ResolutionScope(fs *callgraph.FileSymbols) (packages, names []string) {
	if fs == nil {
		return nil, nil
	}
	pkgSet := make(map[string]struct{})
	nameSet := make(map[string]struct{})
	for _, d := range fs.Defs {
		pkgSet[d.Package] = struct{}{}
		nameSet[d.Symbol] = struct{}{}
	}
	for _, ref := range fs.Refs {
		if ref.RefKind == "reference.import" || !strings.HasPrefix(ref.RefKind, "reference.") {
			continue
		}
		pkgSet[ref.Package] = struct{}{}
		nameSet[ref.Name] = struct{}{}
		if i := strings.LastIndex(ref.Name, "."); i >= 0 {
			nameSet[ref.Name[i+1:]] = struct{}{}
		}
	}
	packages = make([]string, 0, len(pkgSet))
	for p := range pkgSet {
		packages = append(packages, p)
	}
	names = make([]string, 0, len(nameSet))
	for n := range nameSet {
		names = append(names, n)
	}
	sort.Strings(packages)
	sort.Strings(names)
	return packages, names
}

// SymbolResolver holds the lookup tables derived from a workspace symbol map.
// Building them is O(total symbols), so a resolver is created once and reused
// across every file in a build rather than rebuilt per file.
type SymbolResolver struct {
	idByKey    map[nodeKey]int64
	pkgSymbols map[string]map[string]int64
	// idsByName backs the cross-package fallback, and methodsByPkg the
	// "Type.method" suffix match. Both replace full scans of the symbol map and
	// resolve ties by lowest id so a rebuild is reproducible.
	idsByName    map[string]int64
	methodsByPkg map[string]map[string]int64
	// pkgByDir maps a slash-separated source directory to the package declared
	// there. It is what turns an import path into the package name actually used
	// in the index, which matters whenever the two differ - `package semindex`
	// living in .../semantic/index, for example.
	pkgByDir map[string]string
	// importsByPkg is each package's full import surface, resolved to indexed
	// package names. It bounds the fallback for member names whose receiver type
	// could not be inferred. Import scope is per package, not per file: a struct
	// field declared in one file is used from another, and only the declaring file
	// carries the import.
	importsByPkg map[string][]string
}

// SetPackageImports supplies each package's import surface, resolved lazily to
// indexed package names on first use.
func (r *SymbolResolver) SetPackageImports(raw map[string][]string) {
	if r == nil || len(raw) == 0 {
		return
	}
	r.importsByPkg = make(map[string][]string, len(raw))
	for pkg, paths := range raw {
		var resolved []string
		seen := map[string]struct{}{}
		for _, p := range paths {
			target, ok := r.packageForImport(p)
			if !ok || target == pkg {
				continue
			}
			if _, dup := seen[target]; dup {
				continue
			}
			seen[target] = struct{}{}
			resolved = append(resolved, target)
		}
		sort.Strings(resolved)
		r.importsByPkg[pkg] = resolved
	}
}

// SetPackageDirs supplies the directory-to-package mapping used to resolve
// import paths. Without it, import binding falls back to matching the final path
// segment against package names.
func (r *SymbolResolver) SetPackageDirs(pkgByDir map[string]string) {
	if r != nil {
		r.pkgByDir = pkgByDir
	}
}

// packageForImport resolves an import path to an indexed package name. It
// returns false when the path belongs outside the workspace, which is the signal
// that a reference through it must not produce an edge.
func (r *SymbolResolver) packageForImport(importPath string) (string, bool) {
	if importPath == "" {
		return "", false
	}
	path := strings.Trim(strings.ReplaceAll(importPath, "\\", "/"), "/")

	// Prefer a real directory match so a renamed package still resolves.
	best := ""
	bestLen := -1
	for dir, pkg := range r.pkgByDir {
		if dir == "" {
			continue
		}
		if path == dir || strings.HasSuffix(path, "/"+dir) {
			if len(dir) > bestLen {
				best, bestLen = pkg, len(dir)
			}
		}
	}
	if best != "" {
		return best, true
	}

	// Otherwise accept the conventional case where the last segment is the
	// package name, but only if that package is actually indexed.
	seg := path
	if i := strings.LastIndex(seg, "/"); i >= 0 {
		seg = seg[i+1:]
	}
	if _, ok := r.pkgSymbols[seg]; ok {
		return seg, true
	}
	return "", false
}

// NewSymbolResolver indexes symMap for repeated call resolution.
func NewSymbolResolver(symMap map[semindex.SymbolKey]int64) *SymbolResolver {
	r := &SymbolResolver{
		idByKey:      make(map[nodeKey]int64, len(symMap)),
		pkgSymbols:   make(map[string]map[string]int64),
		idsByName:    make(map[string]int64, len(symMap)),
		methodsByPkg: make(map[string]map[string]int64),
	}
	for k, id := range symMap {
		r.idByKey[nodeKey{k.Package, k.Name}] = id
		if r.pkgSymbols[k.Package] == nil {
			r.pkgSymbols[k.Package] = make(map[string]int64)
		}
		r.pkgSymbols[k.Package][k.Name] = id

		if prev, ok := r.idsByName[k.Name]; !ok || id < prev {
			r.idsByName[k.Name] = id
		}
		if i := strings.LastIndex(k.Name, "."); i >= 0 {
			method := k.Name[i+1:]
			if r.methodsByPkg[k.Package] == nil {
				r.methodsByPkg[k.Package] = make(map[string]int64)
			}
			if prev, ok := r.methodsByPkg[k.Package][method]; !ok || id < prev {
				r.methodsByPkg[k.Package][method] = id
			}
		}
	}
	return r
}

// ResolveCalls builds call_index rows from refs using a symbol map. Prefer
// NewSymbolResolver plus Resolve when processing many files.
func ResolveCalls(directory string, fs *callgraph.FileSymbols, symMap map[semindex.SymbolKey]int64) []semindex.CallRecord {
	if fs == nil || len(symMap) == 0 {
		return nil
	}
	return NewSymbolResolver(symMap).Resolve(directory, fs)
}

// Resolve builds call_index rows for one file.
func (r *SymbolResolver) Resolve(directory string, fs *callgraph.FileSymbols) []semindex.CallRecord {
	if fs == nil || r == nil || len(r.idByKey) == 0 {
		return nil
	}

	callerByByte := buildCallerIndex(fs.Defs)
	var calls []semindex.CallRecord
	seen := make(map[string]struct{})

	for _, ref := range fs.Refs {
		if ref.RefKind == "reference.import" {
			continue
		}
		if !strings.HasPrefix(ref.RefKind, "reference.") {
			continue
		}
		// Resolved to a function-local binding: it cannot denote a project symbol,
		// so guessing a same-named one would be a false edge.
		if ref.Local {
			continue
		}
		callerID := r.findCallerID(ref, callerByByte)
		if callerID == 0 {
			continue
		}
		calleeID := r.resolveRef(ref)
		if calleeID == 0 || callerID == calleeID {
			continue
		}
		ct := callgraph.CallDirect
		roles := semindex.SymbolRole(0)
		if ref.RefKind == "reference.call" {
			roles |= semindex.RoleReadAccess
		} else {
			ct = callgraph.CallUses
			// A symbol named but not called may be invoked indirectly later, which
			// is what makes it unsafe to declare dead.
			roles |= semindex.RoleReadAccess
		}
		if callgraph.IsTestPath(fs.RelPath) {
			roles |= semindex.RoleTest
		}
		key := keyCall(callerID, calleeID, ct, fs.RelPath, ref.Line)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		calls = append(calls, semindex.CallRecord{
			Directory:      directory,
			CallerSymbolID: callerID,
			CalleeSymbolID: calleeID,
			CallType:       ct,
			FilePath:       fs.RelPath,
			Line:           ref.Line,
			StartByte:      int(ref.StartByte),
			EndByte:        int(ref.EndByte),
			Roles:          roles,
		})
	}
	return calls
}

type nodeKey struct {
	pkg, symbol string
}

// buildCallerIndex returns defs ordered by start byte so the enclosing
// definition of a reference can be found by scanning back from its position.
func buildCallerIndex(defs []callgraph.SymbolDef) []callgraph.SymbolDef {
	out := append([]callgraph.SymbolDef(nil), defs...)
	sort.Slice(out, func(i, j int) bool { return out[i].StartByte < out[j].StartByte })
	return out
}

// findCallerID returns the id of the innermost definition containing ref, where
// defs is ordered by start byte.
func (r *SymbolResolver) findCallerID(ref callgraph.SymbolRef, defs []callgraph.SymbolDef) int64 {
	// The innermost enclosing definition is the one with the greatest start byte
	// that still covers ref, so search back from the last candidate.
	i := sort.Search(len(defs), func(i int) bool { return defs[i].StartByte > ref.StartByte })
	for i--; i >= 0; i-- {
		if ref.StartByte < defs[i].EndByte {
			return r.idByKey[nodeKey{defs[i].Package, defs[i].Symbol}]
		}
	}
	return 0
}

// resolveRef picks a callee using whatever name binding established, and only
// falls back to matching by name alone when nothing better is known.
func (r *SymbolResolver) resolveRef(ref callgraph.SymbolRef) int64 {
	// Receiver type known: the reference denotes exactly one method.
	if ref.TargetSymbol != "" {
		if id, ok := r.idByKey[nodeKey{ref.Package, ref.TargetSymbol}]; ok {
			return id
		}
		if id, ok := r.pkgSymbols[ref.Package][ref.TargetSymbol]; ok {
			return id
		}
		// Go records methods qualified by receiver, but the Python and TypeScript
		// extractors record them bare, so fall back to the same package before
		// giving up. Still narrower than searching every package.
		if id, ok := r.pkgSymbols[ref.Package][ref.Name]; ok {
			return id
		}
		return 0
	}

	// Qualified through an import: resolve inside that package, or nowhere.
	if ref.TargetPackage != "" {
		pkg, ok := r.packageForImport(ref.TargetPackage)
		if !ok {
			// Outside the workspace (stdlib or a third-party module). Previously a
			// call like sql.Open would latch onto any project symbol named Open.
			return 0
		}
		if id, found := r.pkgSymbols[pkg][ref.Name]; found {
			return id
		}
		if id := r.methodsByPkg[pkg][ref.Name]; id != 0 {
			return id
		}
		return 0
	}

	return r.resolveCallTarget(ref.Name, ref.Package)
}

func (r *SymbolResolver) resolveCallTarget(name, pkg string) int64 {
	if id := r.resolveSymbol(name, pkg); id != 0 {
		return id
	}
	if i := strings.LastIndex(name, "."); i >= 0 {
		method := name[i+1:]
		if id := r.resolveSymbol(method, pkg); id != 0 {
			return id
		}
		if id := r.methodsByPkg[pkg][method]; id != 0 {
			return id
		}
		return 0
	}
	// A bare member name reached here because the receiver's type is unknown, so
	// the index stores the method qualified (Type.name) while the reference is
	// not. Try the file's own package, then only the packages it imports. Both
	// are bounded; searching globally reintroduced exactly the cross-package
	// guessing this resolver exists to avoid.
	if id := r.methodsByPkg[pkg][name]; id != 0 {
		return id
	}
	for _, importedPkg := range r.importsByPkg[pkg] {
		if id := r.methodsByPkg[importedPkg][name]; id != 0 {
			return id
		}
	}
	return 0
}

func (r *SymbolResolver) resolveSymbol(name, pkg string) int64 {
	if id, ok := r.idByKey[nodeKey{pkg, name}]; ok {
		return id
	}
	if id, ok := r.pkgSymbols[pkg][name]; ok {
		return id
	}
	// Fall back to the same name in any package.
	return r.idsByName[name]
}

func keyCall(caller, callee int64, ct callgraph.CallType, file string, line int) string {
	return fmt.Sprintf("%d:%d:%s:%s:%d", caller, callee, ct, file, line)
}
