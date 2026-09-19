package callgraph

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"

	gts "github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars"
)

// SymbolDef is a definition extracted from a source file.
//
// NameStart and Local are filled in by scope resolution. Their zero values mean
// "unknown" and "not a local", so languages without ScopeRules behave as they did
// before name binding existed.
type SymbolDef struct {
	Package   string
	Symbol    string
	Kind      NodeKind
	Line      int
	EndLine   int // last line (1-based), computed from EndByte during extraction
	StartByte uint32
	EndByte   uint32
	// NameStart is the start byte of the declared name, which is where scope
	// membership is decided: a function body is a scope, but the function's own
	// name belongs to the enclosing one.
	NameStart uint32
	Signature string
	// Local marks a declaration inside a function or block. Locals are real
	// declarations but not workspace symbols, so they are kept out of the index.
	Local bool
	// TypeRef is the declared type as written, stripped of pointer/reference
	// decoration. It is what lets a member chain resolve past its first hop.
	TypeRef string
}

// SymbolRef is a reference (a call, a use, or an import) extracted from a file.
//
// Qualifier, TargetPackage, TargetSymbol and Local are filled in by scope
// resolution; empty/false means "no information", which is how unruled languages
// keep their previous resolution behaviour.
type SymbolRef struct {
	Package   string
	Name      string
	RefKind   string
	Line      int
	StartByte uint32
	EndByte   uint32
	// Qualifier is what the reference was made on: the "s" of s.Save() or the
	// "fmt" of fmt.Println().
	Qualifier string
	// TargetPackage is the import path the qualifier resolved to, which lets
	// resolution look in one package instead of guessing across all of them.
	TargetPackage string
	// TargetSymbol is the qualified symbol the reference resolved to, such as
	// "Store.Save" once the receiver's type is known.
	TargetSymbol string
	// Local means the reference resolved to a function-local binding, so it can
	// never denote a project symbol and must not produce a call edge.
	Local bool
	// Write means this occurrence assigns to the symbol rather than reading it.
	Write bool
	// DefID is the index (into the file's Defs slice) of the definition that
	// reaches this use. Zero means unresolved. Populated by buildDefUseChain
	// for same-function variable definitions.
	DefID int
	// NameStart is the start byte of the referenced name itself. For a call it
	// differs from StartByte (which spans the whole call), and it is what lets a
	// later pass tell "the method name in a call" apart from "a field access".
	NameStart uint32
	// ReceiverChain is the qualified member whose type is this reference's
	// receiver, for a chain like s.db.QueryRow where s is a known Store: the
	// chain is "Store.db" and the resolver looks up that member's TypeRef to
	// learn where QueryRow lives.
	ReceiverChain string
}

// InterfaceDef is an interface (or protocol) and the method names it requires.
// It is what lets dynamic dispatch be approximated: a type declaring all of these
// names is a candidate implementation.
type InterfaceDef struct {
	Package string
	Name    string
	Methods []string
	Line    int
}

// FileSymbols holds extracted symbols from one file.
type FileSymbols struct {
	RelPath string
	Defs    []SymbolDef
	Refs    []SymbolRef
	// Interfaces carries method-set information for implementation matching.
	Interfaces []InterfaceDef
}

var goPackageRE = regexp.MustCompile(`(?m)^package\s+(\w+)`)

// ExtractFile parses a source file and returns symbol definitions and references.
func ExtractFile(absPath, root string) (*FileSymbols, error) {
	entry := grammars.DetectLanguage(absPath)
	if entry == nil {
		return nil, nil
	}

	src, skip, err := readSourceFile(absPath)
	if err != nil {
		return nil, err
	}
	if skip {
		return nil, nil
	}

	relPath, err := filepath.Rel(root, absPath)
	if err != nil {
		relPath = absPath
	}
	relPath = filepath.ToSlash(relPath)

	pkg := packageName(entry.Name, relPath, src)
	// Only languages with a hand-written extractor get a case here. Everything
	// else uses the grammar's own tags query; listing those explicitly implied
	// special handling that did not exist, and one arm ("csharp") could never
	// match because the grammar is named c_sharp.
	switch entry.Name {
	case "go":
		return extractGoFile(relPath, pkg, src, entry)
	case "python":
		return extractPythonFile(relPath, pkg, src, entry)
	case "javascript", "typescript", "tsx":
		return extractJSFile(relPath, pkg, src, entry)
	case "rust":
		return extractRustFile(relPath, pkg, src, entry)
	case "java":
		return extractJavaFile(relPath, pkg, src, entry)
	case "c_sharp", "csharp":
		return extractCSharpFile(relPath, pkg, src, entry)
	default:
		return extractGenericFile(relPath, pkg, src, entry)
	}
}

// MaxSourceFileBytes bounds the size of a file the extractor will parse. Real
// hand-written sources sit far below this; anything larger is generated or
// bundled output whose parse would cost more than its symbols are worth.
const MaxSourceFileBytes = 2 << 20 // 2 MiB

// memPressureThreshold is the fraction of the memory limit at which parsing
// becomes too risky. When heap in use exceeds this fraction of GOMEMLIMIT
// (or 4 GiB if unset), new parses are skipped to prevent OOM.
const memPressureThreshold = 0.80

// underMemoryPressure reports whether the Go heap is consuming too much of the
// memory budget for tree-sitter parsing to be safe. The check is deliberately
// cheap (no allocation) so it can run per-file.
func underMemoryPressure() bool {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	limit := memoryLimitBytes()
	return float64(m.HeapInuse) > float64(limit)*memPressureThreshold
}

// memoryLimitBytes returns the effective memory limit in bytes, reading
// GOMEMLIMIT from the environment (matching what main.go sets via
// debug.SetMemoryLimit). Falls back to 4 GiB if unset or unparseable.
func memoryLimitBytes() int64 {
	v := os.Getenv("GOMEMLIMIT")
	if v == "" {
		return 4 << 30
	}
	// Handle human-readable suffixes: "4GiB", "4GB", "4g", etc.
	v = strings.TrimSpace(v)
	multiplier := int64(1)
	suffix := strings.ToUpper(v)
	switch {
	case strings.HasSuffix(suffix, "GIB") || strings.HasSuffix(suffix, "GB") || strings.HasSuffix(suffix, "G"):
		multiplier = 1 << 30
		v = v[:len(v)-len(suffix[len(suffix)-1:])]
	case strings.HasSuffix(suffix, "MIB") || strings.HasSuffix(suffix, "MB") || strings.HasSuffix(suffix, "M"):
		multiplier = 1 << 20
		v = v[:len(v)-len(suffix[len(suffix)-1:])]
	case strings.HasSuffix(suffix, "KIB") || strings.HasSuffix(suffix, "KB") || strings.HasSuffix(suffix, "K"):
		multiplier = 1 << 10
		v = v[:len(v)-len(suffix[len(suffix)-1:])]
	}
	n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	if err != nil || n <= 0 {
		return 4 << 30
	}
	return n * multiplier
}

// heapInUse returns the current heap in use in MiB (for logging).
func heapInUse() uint64 {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapInuse >> 20
}

// binarySniffBytes is how much of a file is examined for NUL bytes.
const binarySniffBytes = 8 << 10

// readSourceFile reads path for parsing. It reports skip=true (with no error)
// when the file is too large, memory pressure is too high, or looks binary, so
// callers treat it as "not a source file" rather than as a failure.
//
// W-3 optimization: reads the file first and checks size from len(data),
// avoiding a separate stat() syscall per file.
func readSourceFile(path string) (src []byte, skip bool, err error) {
	data, err := readFileBytes(path)
	if err != nil {
		return nil, false, err
	}
	if len(data) > MaxSourceFileBytes {
		slog.Debug("callgraph: skipping oversized file",
			"file", path, "bytes", len(data), "limit", MaxSourceFileBytes)
		return nil, true, nil
	}
	if isBinary(data) {
		slog.Debug("callgraph: skipping binary file", "file", path)
		return nil, true, nil
	}
	// Memory pressure guard: when the GC has not kept up with allocations,
	// tree-sitter parsing of even modest files can push the process into OOM.
	// Skip files when heap usage exceeds 80% of GOMEMLIMIT (or 4 GiB default).
	if underMemoryPressure() {
		slog.Debug("callgraph: skipping file under memory pressure",
			"file", path, "heap", heapInUse())
		return nil, true, nil
	}
	return data, false, nil
}

// isBinary treats a NUL byte near the start of a file as the binary marker, the
// same heuristic Git uses.
func isBinary(data []byte) bool {
	head := data
	if len(head) > binarySniffBytes {
		head = head[:binarySniffBytes]
	}
	return bytes.IndexByte(head, 0) >= 0
}

// relativeTo returns a slash-separated path relative to root.
func relativeTo(root, absPath string) string {
	rel, err := filepath.Rel(root, absPath)
	if err != nil {
		return filepath.ToSlash(absPath)
	}
	return filepath.ToSlash(rel)
}

func packageName(langName, relPath string, src []byte) string {
	switch langName {
	case "go":
		if m := goPackageRE.FindSubmatch(src); len(m) > 1 {
			return string(m[1])
		}
	}
	dir := filepath.Dir(relPath)
	if dir == "." {
		return filepath.Base(strings.TrimSuffix(relPath, filepath.Ext(relPath)))
	}
	return strings.ReplaceAll(dir, string(filepath.Separator), "/")
}


func extractGenericFile(relPath, pkg string, src []byte, entry *grammars.LangEntry) (*FileSymbols, error) {
	return extractWithTagsQuery(relPath, pkg, src, entry, grammars.ResolveTagsQuery(*entry))
}

func nodeKindFromDefinition(kind string) NodeKind {
	switch kind {
	case "definition.function":
		return KindFunction
	case "definition.method":
		return KindMethod
	case "definition.constructor":
		return KindConstructor
	case "definition.class", "definition.type":
		return KindType
	case "definition.interface":
		return KindInterface
	case "definition.field":
		return KindField
	case "definition.constant":
		return KindConst
	case "definition.variable":
		return KindVariable
	case "definition.module":
		return KindModule
	default:
		return KindFunction
	}
}

func callTypeFromReference(kind string) CallType {
	switch kind {
	case "reference.call":
		return CallDirect
	default:
		return CallUses
	}
}

func textSpan(src []byte, r gts.Range) string {
	if int(r.EndByte) > len(src) {
		r.EndByte = uint32(len(src))
	}
	if int(r.StartByte) >= int(r.EndByte) {
		return ""
	}
	return string(src[r.StartByte:r.EndByte])
}

func truncateSignature(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= 200 {
		return s
	}
	return s[:200] + "..."
}
