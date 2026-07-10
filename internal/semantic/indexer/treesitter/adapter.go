package treesitter

import (
	"fmt"
	"path/filepath"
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
		symbols = append(symbols, semindex.SymbolRecord{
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

// ResolveCalls builds call_index rows from refs using a symbol map.
func ResolveCalls(directory string, fs *callgraph.FileSymbols, symMap map[semindex.SymbolKey]int64) []semindex.CallRecord {
	if fs == nil || len(symMap) == 0 {
		return nil
	}
	nodeIDByKey := make(map[nodeKey]int64, len(symMap))
	pkgSymbols := make(map[string]map[string]int64)
	for k, id := range symMap {
		nodeIDByKey[nodeKey{k.Package, k.Name}] = id
		if pkgSymbols[k.Package] == nil {
			pkgSymbols[k.Package] = make(map[string]int64)
		}
		pkgSymbols[k.Package][k.Name] = id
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
		callerID := findCallerID(ref, callerByByte, nodeIDByKey)
		if callerID == 0 {
			continue
		}
		calleeID := resolveCallTarget(ref.Name, ref.Package, nodeIDByKey, pkgSymbols)
		if calleeID == 0 || callerID == calleeID {
			continue
		}
		ct := callgraph.CallDirect
		if ref.RefKind != "reference.call" {
			ct = callgraph.CallUses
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
		})
	}
	return calls
}

type nodeKey struct {
	pkg, symbol string
}

func buildCallerIndex(defs []callgraph.SymbolDef) []callgraph.SymbolDef {
	out := append([]callgraph.SymbolDef(nil), defs...)
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j].StartByte < out[i].StartByte {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

func findCallerID(ref callgraph.SymbolRef, defs []callgraph.SymbolDef, nodeIDByKey map[nodeKey]int64) int64 {
	var best *callgraph.SymbolDef
	for i := range defs {
		d := &defs[i]
		if ref.StartByte < d.StartByte || ref.StartByte >= d.EndByte {
			continue
		}
		if best == nil || d.StartByte > best.StartByte {
			best = d
		}
	}
	if best == nil {
		return 0
	}
	return nodeIDByKey[nodeKey{best.Package, best.Symbol}]
}

func resolveCallTarget(name, pkg string, nodeIDByKey map[nodeKey]int64, pkgSymbols map[string]map[string]int64) int64 {
	if id := resolveSymbol(name, pkg, nodeIDByKey, pkgSymbols); id != 0 {
		return id
	}
	if i := strings.LastIndex(name, "."); i >= 0 {
		method := name[i+1:]
		if id := resolveSymbol(method, pkg, nodeIDByKey, pkgSymbols); id != 0 {
			return id
		}
		for sym, id := range pkgSymbols[pkg] {
			if strings.HasSuffix(sym, "."+method) || sym == method {
				return id
			}
		}
	}
	return 0
}

func resolveSymbol(name, pkg string, nodeIDByKey map[nodeKey]int64, pkgSymbols map[string]map[string]int64) int64 {
	if id, ok := nodeIDByKey[nodeKey{pkg, name}]; ok {
		return id
	}
	if syms, ok := pkgSymbols[pkg]; ok {
		if id, ok := syms[name]; ok {
			return id
		}
	}
	for key, id := range nodeIDByKey {
		if key.symbol == name {
			return id
		}
	}
	return 0
}

func keyCall(caller, callee int64, ct callgraph.CallType, file string, line int) string {
	return fmt.Sprintf("%d:%d:%s:%s:%d", caller, callee, ct, file, line)
}
