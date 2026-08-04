package pipeline

import (
	"context"
	"strconv"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	semindex "github.com/prasenjeet-symon/minicode/internal/semantic/index"
	"github.com/prasenjeet-symon/minicode/internal/semantic/indexer/gotypes"
)

// Go type-checked backend, layered over the tree-sitter baseline.
//
// The baseline always runs and covers every language. This replaces its facts for
// the Go files a real type check managed to cover, and leaves everything else
// alone. Override rather than merge: two views of the same file cannot be
// reconciled, because the disagreements are exactly where the syntax pass guessed.
//
// Every outcome is recorded, including unavailability, so a machine producing less
// accurate results can be told apart from one where indexing silently failed.

// applyGoTypes upgrades Go files to type-checked facts where possible.
func (p *Pipeline) applyGoTypes(ctx context.Context, directory string) error {
	status := semindex.BackendStatus{
		Directory: directory,
		Backend:   semindex.SourceGoTypes,
	}

	av := gotypes.Available(directory)
	if !av.OK {
		status.Detail = av.Reason
		return p.Index.RecordBackendStatus(status)
	}
	status.Available = true

	res, err := gotypes.Index(ctx, directory)
	if err != nil {
		// The baseline stays as it is. A failed type check means less precision,
		// never less data.
		status.Degraded = true
		status.Detail = truncateDetail(err.Error())
		_ = p.Index.RecordBackendStatus(status)
		return nil
	}
	if len(res.Symbols) == 0 {
		status.Degraded = true
		status.Detail = "类型检查未产出符号，保留 tree-sitter 结果"
		return p.Index.RecordBackendStatus(status)
	}

	if err := p.Index.DeleteFactsForFiles(directory, res.Files); err != nil {
		return err
	}

	symbols := make([]semindex.SymbolRecord, 0, len(res.Symbols))
	for _, s := range res.Symbols {
		visibility := semindex.VisibilityPrivate
		if s.Exported {
			visibility = semindex.VisibilityExported
		}
		symbols = append(symbols, semindex.SymbolRecord{
			Directory:     directory,
			Language:      "go",
			Package:       s.Package,
			Name:          s.Name,
			QualifiedName: semindex.QualifiedName(s.Package, s.Name),
			Kind:          callgraph.NodeKind(s.Kind),
			FilePath:      s.FilePath,
			Line:          s.Line,
			EndLine:       s.EndLine,
			Signature:     s.Signature,
			TypeRef:       s.TypeRef,
			Visibility:    visibility,
			Flags:         goSymbolFlags(s),
			Source:        semindex.SourceGoTypes,
		})
	}
	if _, err := p.Index.UpsertSymbolsBatch(symbols); err != nil {
		return err
	}

	// Reload after insert: reference resolution needs the ids the database
	// assigned, and baseline symbols for other languages are still in play.
	symMap, err := p.Index.LoadSymbolMap(directory)
	if err != nil {
		return err
	}

	var calls []semindex.CallRecord
	seen := map[string]struct{}{}
	for _, r := range res.References {
		callerID := symMap[semindex.SymbolKey{Package: r.FromPackage, Name: r.FromSymbol}]
		calleeID := symMap[semindex.SymbolKey{Package: r.ToPackage, Name: r.ToSymbol}]
		if callerID == 0 || calleeID == 0 || callerID == calleeID {
			// A reference to something outside the workspace (stdlib, a module) has
			// no symbol to point at; dropping it is correct rather than guessing.
			continue
		}
		ct := callgraph.CallUses
		if r.IsCall {
			ct = callgraph.CallDirect
		}
		roles := semindex.RoleReadAccess
		if r.IsWrite {
			roles = semindex.RoleWriteAccess
		}
		if callgraph.IsTestPath(r.FilePath) {
			roles |= semindex.RoleTest
		}
		key := dedupKey(callerID, calleeID, string(ct), r.FilePath, r.Line)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		calls = append(calls, semindex.CallRecord{
			Directory:      directory,
			CallerSymbolID: callerID,
			CalleeSymbolID: calleeID,
			CallType:       ct,
			FilePath:       r.FilePath,
			Line:           r.Line,
			StartByte:      r.StartByte,
			EndByte:        r.EndByte,
			Roles:          roles,
			Source:         semindex.SourceGoTypes,
		})
	}
	if err := p.Index.UpsertCallsBatch(calls); err != nil {
		return err
	}

	// Exact interface satisfaction replaces the structural guess for Go.
	var relations []semindex.SymbolRelation
	var ifaceMethodIDs []int64
	for _, im := range res.Implementations {
		typeID := symMap[semindex.SymbolKey{Package: im.TypePackage, Name: im.TypeName}]
		ifaceID := symMap[semindex.SymbolKey{Package: im.IfacePackage, Name: im.IfaceName}]
		if typeID == 0 || ifaceID == 0 {
			continue
		}
		relations = append(relations, semindex.SymbolRelation{
			Directory: directory, FromID: typeID, ToID: ifaceID,
			Kind: semindex.RelationImplementation,
		})
		// Methods reachable through the interface must not be reported unused.
		prefix := im.TypeName + "."
		for key, id := range symMap {
			if key.Package == im.TypePackage && strings.HasPrefix(key.Name, prefix) {
				ifaceMethodIDs = append(ifaceMethodIDs, id)
			}
		}
	}
	if err := p.Index.UpsertRelationsBatch(relations); err != nil {
		return err
	}
	if err := p.Index.AddSymbolFlags(ifaceMethodIDs, semindex.FlagInterfaceMethod); err != nil {
		return err
	}

	status.FilesCovered = len(res.Files)
	status.Degraded = res.Degraded
	if res.Degraded {
		status.Detail = "部分包未通过类型检查，覆盖不完整；其余文件保留 tree-sitter 结果"
	}
	return p.Index.RecordBackendStatus(status)
}

func goSymbolFlags(s gotypes.Symbol) semindex.SymbolFlags {
	var flags semindex.SymbolFlags
	isTest := callgraph.IsTestPath(s.FilePath)
	if isTest {
		flags |= semindex.FlagTestSymbol
	}
	name := callgraph.MethodName(s.Name)
	switch name {
	case "main", "init", "TestMain":
		flags |= semindex.FlagEntryPoint
	}
	if isTest && (strings.HasPrefix(name, "Test") ||
		strings.HasPrefix(name, "Benchmark") || strings.HasPrefix(name, "Fuzz")) {
		flags |= semindex.FlagEntryPoint
	}
	return flags
}

func dedupKey(caller, callee int64, ct, file string, line int) string {
	return strings.Join([]string{
		strconv.FormatInt(caller, 10),
		strconv.FormatInt(callee, 10),
		ct,
		file,
		strconv.Itoa(line),
	}, "|")
}

func truncateDetail(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	if len(s) <= 300 {
		return s
	}
	return s[:300] + "..."
}
