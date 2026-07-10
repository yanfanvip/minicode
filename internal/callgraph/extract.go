package callgraph

import (
	"path/filepath"
	"regexp"
	"strings"

	gts "github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars"
)

// SymbolDef is a definition extracted from a source file.
type SymbolDef struct {
	Package   string
	Symbol    string
	Kind      NodeKind
	Line      int
	StartByte uint32
	EndByte   uint32
	Signature string
}

// SymbolRef is a reference (typically a call) extracted from a source file.
type SymbolRef struct {
	Package   string
	Name      string
	RefKind   string
	Line      int
	StartByte uint32
	EndByte   uint32
}

// FileSymbols holds extracted symbols from one file.
type FileSymbols struct {
	RelPath string
	Defs    []SymbolDef
	Refs    []SymbolRef
}

var goPackageRE = regexp.MustCompile(`(?m)^package\s+(\w+)`)

// ExtractFile parses a source file and returns symbol definitions and references.
func ExtractFile(absPath, root string) (*FileSymbols, error) {
	entry := grammars.DetectLanguage(absPath)
	if entry == nil {
		return nil, nil
	}

	src, err := readSourceFile(absPath)
	if err != nil {
		return nil, err
	}

	relPath, err := filepath.Rel(root, absPath)
	if err != nil {
		relPath = absPath
	}
	relPath = filepath.ToSlash(relPath)

	pkg := packageName(entry.Name, relPath, src)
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
	case "csharp", "c_sharp":
		return extractGenericFile(relPath, pkg, src, entry)
	case "kotlin":
		return extractGenericFile(relPath, pkg, src, entry)
	case "cpp", "c":
		return extractGenericFile(relPath, pkg, src, entry)
	case "ruby":
		return extractGenericFile(relPath, pkg, src, entry)
	case "php":
		return extractGenericFile(relPath, pkg, src, entry)
	case "swift":
		return extractGenericFile(relPath, pkg, src, entry)
	case "scala":
		return extractGenericFile(relPath, pkg, src, entry)
	default:
		return extractGenericFile(relPath, pkg, src, entry)
	}
}

func readSourceFile(path string) ([]byte, error) {
	return readFileBytes(path)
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
