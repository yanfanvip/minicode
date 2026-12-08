package pipeline

import (
	"context"
	"fmt"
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

// backendOutcome is one backend's analysis, ready to be written.
//
// res is nil when there is nothing to apply and status alone should be recorded.
type backendOutcome struct {
	backend langBackend
	status  semindex.BackendStatus
	res     *backend.Result
}

// applyBackends upgrades whatever each backend can cover. It returns the symbol
// map as it stood after the last backend was applied, or nil if none was, so the
// caller can reuse it instead of loading the whole table again.
//
// Backends run serially to avoid fork-bombing the machine: each one invokes a
// heavy toolchain (go list, Node+tsc, clang), and running four concurrently
// quadruples peak CPU and memory. Serial execution trades wall-clock for
// predictability and lower peak RSS.
//
// To avoid repeated full-table SELECTs, an existing symMap may be passed in; each
// backend that writes symbols will reload the map once and the result is forwarded
// to the next backend, so at most N reloads happen (one per successful write).
//
// Backends are opt-in: by default only the tree-sitter baseline runs, because
// type-checking costs several times the syntax baseline (about 78% of a full
// build). Enable explicitly via environment variables:
//
//	MINICODE_ENABLE_BACKENDS=all              – run every available backend
//	MINICODE_ENABLE_BACKENDS=go-types,clang   – run a subset
//
//	MINICODE_DISABLE_BACKENDS=all             – force all off (wins over enable)
//
// See backend.Disabled for the exact precedence.
func (p *Pipeline) applyBackends(ctx context.Context, directory string, existingSymMap map[semindex.SymbolKey]int64) (map[semindex.SymbolKey]int64, error) {
	bs := p.backends()

	symMap := existingSymMap
	for _, b := range bs {
		if ctx.Err() != nil {
			return symMap, ctx.Err()
		}
		// Each backend owns a different language, none reads or writes the
		// index concurrently, so serialization is safe and avoids fork-bombing.
		o := p.analyzeBackend(ctx, directory, b)
		m, err := p.writeBackendOutcome(directory, o, symMap)
		if err != nil {
			// One backend failing must not abandon the others or the baseline.
			slog.Warn("precise backend failed", "backend", o.backend.source, "err", err)
			continue
		}
		if m != nil {
			symMap = m
		}
	}
	return symMap, nil
}

// analyzeBackend probes and runs one backend. It touches no shared state, which is
// what lets them run serially without contention.
func (p *Pipeline) analyzeBackend(ctx context.Context, directory string, b langBackend) backendOutcome {
	out := backendOutcome{
		backend: b,
		status:  semindex.BackendStatus{Directory: directory, Backend: b.source},
	}

	// An explicit off switch is checked before probing: someone who wants the fast
	// baseline should not pay for a toolchain probe, and the recorded reason has to
	// say it was a choice rather than a missing dependency.
	if off, why := backend.Disabled(b.source); off {
		out.status.Detail = why
		return out
	}

	av := b.available(directory)
	if !av.OK {
		out.status.Detail = av.Reason
		return out
	}
	out.status.Available = true

	// The parent context carries the caller's timeout/cancellation. Each backend
	// applies its own tighter deadline inside (nodebackend 4 min, pybackend 3 min,
	// clangbackend 5 min), so we do not wrap with an additional outer timeout that
	// would kill a backend before its own deadline — and potentially leave orphan
	// subprocesses.
	res, err := p.runBackendIndex(ctx, directory, b)
	if err != nil {
		// The baseline stays as it is. A failed analysis means less precision,
		// never less data.
		out.status.Degraded = true
		out.status.Detail = truncateDetail(err.Error())
		return out
	}
	if res == nil || len(res.Symbols) == 0 || len(res.Files) == 0 {
		out.status.Degraded = true
		out.status.Detail = "未产出符号，保留 tree-sitter 结果"
		return out
	}
	out.res = res
	return out
}

// runBackendIndex turns a panic in an analyser into an error. On the build
// goroutine a panic was caught by the caller's recover; from a worker goroutine it
// would take the process down.
func (p *Pipeline) runBackendIndex(ctx context.Context, directory string, b langBackend) (res *backend.Result, err error) {
	defer func() {
		if r := recover(); r != nil {
			res, err = nil, fmt.Errorf("backend panicked: %v", r)
		}
	}()
	return b.index(ctx, directory)
}

// writeBackendOutcome applies one analysis to the index. It returns the symbol
// map when facts were written (a reload happens only when the backend produced
// new symbols and there is no usable map yet), nil when only a status was recorded.
// The caller passes its running symMap so a reload on one backend benefits the next.
func (p *Pipeline) writeBackendOutcome(directory string, o backendOutcome, currentSymMap map[semindex.SymbolKey]int64) (map[semindex.SymbolKey]int64, error) {
	b, status, res := o.backend, o.status, o.res
	if res == nil {
		return nil, p.Index.RecordBackendStatus(status)
	}

	if err := p.Index.DeleteFactsForFiles(directory, res.Files); err != nil {
		return nil, err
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
	if err := p.Index.UpsertSymbolsBatch(symbols); err != nil {
		return nil, err
	}

	// After insert: reference resolution needs the ids the database assigned, and
	// baseline symbols for other languages are still in play. Reload is unavoidable
	// once per backend that writes symbols because the DB assigned new ids; we
	// cannot skip it.
	symMap, err := p.Index.LoadSymbolMap(directory)
	if err != nil {
		return nil, err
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
		return nil, err
	}

	// Language-decided interface satisfaction replaces the structural guess.
	//
	// Members are looked up per package. Scanning symMap once per implementation
	// made this O(implementations x workspace symbols), which on a large repository
	// dominated the whole backend phase.
	var relations []semindex.SymbolRelation
	var ifaceMethodIDs []int64
	symbolsByPkg := groupSymbolsByPackage(symMap, res.Implementations)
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
		for _, s := range symbolsByPkg[im.TypePackage] {
			if strings.HasPrefix(s.name, prefix) {
				ifaceMethodIDs = append(ifaceMethodIDs, s.id)
			}
		}
	}
	if err := p.Index.UpsertRelationsBatch(relations); err != nil {
		return nil, err
	}
	if err := p.Index.AddSymbolFlags(ifaceMethodIDs, semindex.FlagInterfaceMethod); err != nil {
		return nil, err
	}

	status.FilesCovered = len(res.Files)
	status.Degraded = res.Degraded
	if res.Degraded {
		status.Detail = "部分输入未通过分析，覆盖不完整；其余文件保留 tree-sitter 结果"
	}
	slog.Debug("precise backend applied", "backend", b.source,
		"files", len(res.Files), "symbols", len(symbols), "edges", len(calls),
		"implementations", len(relations), "degraded", res.Degraded)
	if err := p.Index.RecordBackendStatus(status); err != nil {
		return nil, err
	}
	return symMap, nil
}

// indexedSymbol is a symbol's name and id, grouped by package for prefix lookups.
type indexedSymbol struct {
	name string
	id   int64
}

// groupSymbolsByPackage indexes symMap by package, but only for the packages the
// implementations actually ask about — grouping the whole workspace would cost more
// than the scans it replaces when there are few implementations.
func groupSymbolsByPackage(symMap map[semindex.SymbolKey]int64, impls []backend.Implementation) map[string][]indexedSymbol {
	if len(impls) == 0 {
		return nil
	}
	wanted := make(map[string]struct{}, len(impls))
	for _, im := range impls {
		wanted[im.TypePackage] = struct{}{}
	}
	out := make(map[string][]indexedSymbol, len(wanted))
	for key, id := range symMap {
		if _, ok := wanted[key.Package]; !ok {
			continue
		}
		out[key.Package] = append(out[key.Package], indexedSymbol{name: key.Name, id: id})
	}
	return out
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
	// S-2: Use strconv + string concatenation instead of strings.Join to avoid
	// slice allocation and intermediate string copies.
	return strconv.FormatInt(caller, 10) + "|" + strconv.FormatInt(callee, 10) + "|" + ct + "|" + file + "|" + strconv.Itoa(line)
}

func truncateDetail(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	if len(s) <= 300 {
		return s
	}
	return s[:300] + "..."
}
