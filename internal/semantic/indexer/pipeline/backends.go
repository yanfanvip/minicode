package pipeline

import (
	"context"
	"log/slog"
	"strconv"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	semindex "github.com/prasenjeet-symon/minicode/internal/semantic/index"
	"github.com/prasenjeet-symon/minicode/internal/semantic/indexer/backend"
	"github.com/prasenjeet-symon/minicode/internal/semantic/indexer/clangbackend"
	"github.com/prasenjeet-symon/minicode/internal/semantic/indexer/gotypes"
	"github.com/prasenjeet-symon/minicode/internal/semantic/indexer/nodebackend"
	"github.com/prasenjeet-symon/minicode/internal/semantic/indexer/pybackend"
)

// Precise backends layered over the tree-sitter baseline.
//
// The baseline always runs and covers every language. Each backend here replaces
// the baseline's facts for the files it actually covered, and nothing else.
// Override rather than merge: two views of one file cannot be reconciled, because
// the disagreements are exactly where the syntax pass guessed.
//
// Backends do not overlap - one owns Go files, another TypeScript and JavaScript,
// another Python, another C and C++ - so the order they run in does not matter.
// Every outcome is recorded, including unavailability, so a machine that produces
// weaker results can be told apart from one where indexing silently failed.

// langBackend is one precise analyser.
type langBackend struct {
	// source is the provenance name stored on every fact it produces.
	source    string
	available func(dir string) backend.Availability
	index     func(ctx context.Context, dir string) (*backend.Result, error)
}

func (p *Pipeline) backends() []langBackend {
	return []langBackend{
		{semindex.SourceGoTypes, gotypes.Available, gotypes.Index},
		{semindex.SourceTSCompiler, nodebackend.Available, nodebackend.Index},
		{semindex.SourcePySymtable, pybackend.Available, pybackend.Index},
		{semindex.SourceClang, clangbackend.Available, clangbackend.Index},
	}
}

// applyBackends upgrades whatever each backend can cover.
func (p *Pipeline) applyBackends(ctx context.Context, directory string) error {
	for _, b := range p.backends() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := p.applyBackend(ctx, directory, b); err != nil {
			// One backend failing must not abandon the others or the baseline.
			slog.Warn("precise backend failed", "backend", b.source, "err", err)
		}
	}
	return nil
}

func (p *Pipeline) applyBackend(ctx context.Context, directory string, b langBackend) error {
	status := semindex.BackendStatus{Directory: directory, Backend: b.source}

	// An explicit off switch is checked before probing: someone who wants the fast
	// baseline should not pay for a toolchain probe, and the recorded reason has to
	// say it was a choice rather than a missing dependency.
	if off, why := backend.Disabled(b.source); off {
		status.Detail = why
		return p.Index.RecordBackendStatus(status)
	}

	av := b.available(directory)
	if !av.OK {
		status.Detail = av.Reason
		return p.Index.RecordBackendStatus(status)
	}
	status.Available = true

	res, err := b.index(ctx, directory)
	if err != nil {
		// The baseline stays as it is. A failed analysis means less precision,
		// never less data.
		status.Degraded = true
		status.Detail = truncateDetail(err.Error())
		_ = p.Index.RecordBackendStatus(status)
		return nil
	}
	if res == nil || len(res.Symbols) == 0 || len(res.Files) == 0 {
		status.Degraded = true
		status.Detail = "未产出符号，保留 tree-sitter 结果"
		return p.Index.RecordBackendStatus(status)
	}

	if err := p.Index.DeleteFactsForFiles(directory, res.Files); err != nil {
		return err
	}

	language := res.Language
	symbols := make([]semindex.SymbolRecord, 0, len(res.Symbols))
	for _, s := range res.Symbols {
		visibility := semindex.VisibilityPrivate
		if s.Exported {
			visibility = semindex.VisibilityExported
		}
		symbols = append(symbols, semindex.SymbolRecord{
			Directory:     directory,
			Language:      language,
			Package:       s.Package,
			Name:          s.Name,
			QualifiedName: semindex.QualifiedName(s.Package, s.Name),
			Kind:          callgraph.NodeKind(s.Kind),
			FilePath:      s.FilePath,
			Line:          s.Line,
			EndLine:       s.EndLine,
			Signature:     s.Signature,
			Doc:           s.Doc,
			TypeRef:       s.TypeRef,
			Visibility:    visibility,
			Flags:         backendSymbolFlags(s),
			Source:        b.source,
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
			// A reference to something outside the workspace has no symbol to point
			// at; dropping it is correct rather than inventing a target.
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
			Source:         b.source,
		})
	}
	if err := p.Index.UpsertCallsBatch(calls); err != nil {
		return err
	}

	// Language-decided interface satisfaction replaces the structural guess.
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
		status.Detail = "部分输入未通过分析，覆盖不完整；其余文件保留 tree-sitter 结果"
	}
	slog.Debug("precise backend applied", "backend", b.source,
		"files", len(res.Files), "symbols", len(symbols), "edges", len(calls),
		"implementations", len(relations), "degraded", res.Degraded)
	return p.Index.RecordBackendStatus(status)
}

// backendSymbolFlags marks what makes a symbol reachable outside the graph.
func backendSymbolFlags(s backend.Symbol) semindex.SymbolFlags {
	var flags semindex.SymbolFlags
	isTest := callgraph.IsTestPath(s.FilePath)
	if isTest {
		flags |= semindex.FlagTestSymbol
	}
	name := callgraph.MethodName(s.Name)
	switch name {
	case "main", "init", "TestMain", "__init__", "__main__":
		flags |= semindex.FlagEntryPoint
	}
	if isTest && (strings.HasPrefix(name, "Test") ||
		strings.HasPrefix(name, "Benchmark") || strings.HasPrefix(name, "Fuzz") ||
		strings.HasPrefix(name, "test_") || strings.HasPrefix(name, "it") ||
		strings.HasPrefix(name, "describe")) {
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
