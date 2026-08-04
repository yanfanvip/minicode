package semantic

import (
	"context"
	"fmt"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	semindex "github.com/prasenjeet-symon/minicode/internal/semantic/index"
)

// Unreferenced-symbol reporting.
//
// This is deliberately not called dead-code detection. Declaring code dead
// requires a sound call graph, and this graph is derived from syntax plus name
// binding, with no type information. It cannot see reflection, dispatch it failed
// to match structurally, code generation, build-tag-excluded callers, or any
// consumer outside the workspace. Every missing edge turns into a confident false
// positive, and acting on one deletes working code.
//
// So the output is candidates carrying the reasons they might be wrong, and a
// confidence that never reaches certainty.

// Confidence tiers for an unreferenced candidate.
const (
	ConfidenceLow    = "low"
	ConfidenceMedium = "medium"
	ConfidenceHigh   = "high"
)

// UnreferencedCandidate is one symbol with no discoverable reference.
type UnreferencedCandidate struct {
	Symbol     SymbolHit `json:"symbol"`
	Confidence string    `json:"confidence"`
	// Caveats are the specific reasons this may be a false positive.
	Caveats []string `json:"caveats,omitempty"`
}

// UnreferencedResult is the full report, including its own limitations.
type UnreferencedResult struct {
	Candidates []UnreferencedCandidate `json:"candidates"`
	// Excluded counts symbols withheld because something marked them reachable.
	Excluded map[string]int `json:"excluded,omitempty"`
	// Limitations always lists what this analysis structurally cannot see.
	Limitations []string `json:"limitations"`
	Truncated   bool     `json:"truncated,omitempty"`
}

// analysisLimitations are inherent to a syntax-derived graph and are reported
// every time, so a caller is never left believing the result is exhaustive.
var analysisLimitations = []string{
	"无类型信息：接口/虚方法分派仅按方法名结构匹配，匹配失败的调用不产生边",
	"反射、代码生成、字符串路由注册等间接调用不可见",
	"build tag / 条件编译排除的调用方不可见",
	"导出符号可能被工作区外部消费者使用，无引用不代表无用",
}

// Unreferenced reports symbols that no indexed reference reaches.
func (e *Engine) Unreferenced(ctx context.Context, directory string, kinds []string, limit int) (*UnreferencedResult, error) {
	_ = ctx
	if e.Index == nil {
		return nil, fmt.Errorf("semantic index unavailable")
	}
	if limit <= 0 {
		limit = 50
	}
	if len(kinds) == 0 {
		// Only callable things: an unreferenced type or const is usually a data
		// definition, not removable code.
		kinds = []string{string(callgraph.KindFunction), string(callgraph.KindMethod)}
	}

	recs, err := e.Index.UnreferencedSymbols(directory, kinds, limit+1)
	if err != nil {
		return nil, err
	}
	res := &UnreferencedResult{
		Excluded:    map[string]int{},
		Limitations: analysisLimitations,
	}
	if len(recs) > limit {
		recs = recs[:limit]
		res.Truncated = true
	}

	for _, rec := range recs {
		cand := UnreferencedCandidate{Symbol: recordToHit(rec)}
		cand.Confidence, cand.Caveats = gradeCandidate(rec)
		res.Candidates = append(res.Candidates, cand)
	}

	if counts, err := e.Index.ReachabilityExclusionCounts(directory); err == nil {
		res.Excluded = counts
	}
	return res, nil
}

// gradeCandidate assigns confidence from what is knowable syntactically. An
// unexported symbol in a language with real visibility rules is the only case
// that can approach high confidence, because its callers must be in this
// workspace.
func gradeCandidate(rec semindex.SymbolRecord) (string, []string) {
	var caveats []string
	confidence := ConfidenceMedium

	if rec.Visibility == semindex.VisibilityExported {
		confidence = ConfidenceLow
		caveats = append(caveats, "符号已导出，可能被工作区外部调用")
	} else {
		confidence = ConfidenceHigh
	}

	name := callgraph.MethodName(rec.Name)
	if rec.Kind == callgraph.KindMethod {
		// A method may still be reached through an interface whose method set was
		// not matched structurally.
		if confidence == ConfidenceHigh {
			confidence = ConfidenceMedium
		}
		caveats = append(caveats, "方法可能通过未能结构匹配的接口分派调用")
	}
	if looksFrameworkInvoked(name) {
		confidence = ConfidenceLow
		caveats = append(caveats, "命名形似框架/运行时回调入口")
	}
	if rec.Doc != "" && strings.Contains(strings.ToLower(rec.Doc), "deprecated") {
		caveats = append(caveats, "文档标记为 deprecated，可能仍有外部调用方")
	}
	return confidence, caveats
}

// looksFrameworkInvoked flags naming shapes that runtimes call directly.
func looksFrameworkInvoked(name string) bool {
	for _, p := range []string{"Handle", "Serve", "ServeHTTP", "Middleware", "Hook", "Callback", "On"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	for _, s := range []string{"Handler", "Hook", "Callback"} {
		if strings.HasSuffix(name, s) {
			return true
		}
	}
	return false
}

// ImplementationsResult pairs a symbol with the interfaces it satisfies and the
// types that satisfy it.
type ImplementationsResult struct {
	Symbol       SymbolHit   `json:"symbol"`
	Implementers []SymbolHit `json:"implementers,omitempty"`
	Implements   []SymbolHit `json:"implements,omitempty"`
	// Approximate is always true: matching is structural, by method name.
	Approximate bool `json:"approximate"`
}

// Implementations reports the recorded implementation relationships for a symbol.
func (e *Engine) Implementations(ctx context.Context, ref SymbolRef) (*ImplementationsResult, error) {
	_ = ctx
	if e.Index == nil {
		return nil, fmt.Errorf("semantic index unavailable")
	}
	id := ref.ID
	if id == 0 {
		hits, err := e.Search(context.Background(), Query{
			Directory: ref.Directory, Text: ref.Name, Limit: 1,
		})
		if err != nil {
			return nil, err
		}
		if len(hits) == 0 {
			return nil, nil
		}
		id = hits[0].ID
	}
	rec, err := e.Index.GetSymbol(id)
	if err != nil || rec == nil {
		return nil, err
	}
	implementers, implemented, err := e.Index.ImplementationsOf(id)
	if err != nil {
		return nil, err
	}
	out := &ImplementationsResult{Symbol: recordToHit(*rec), Approximate: true}
	for _, r := range implementers {
		out.Implementers = append(out.Implementers, recordToHit(r))
	}
	for _, r := range implemented {
		out.Implements = append(out.Implements, recordToHit(r))
	}
	return out, nil
}

// ReferenceDetail is one occurrence with its SCIP roles decoded.
type ReferenceDetail struct {
	Caller   SymbolHit `json:"caller"`
	FilePath string    `json:"filePath"`
	Line     int       `json:"line"`
	CallType string    `json:"callType"`
	FromTest bool      `json:"fromTest,omitempty"`
}

// ReferencesDetailed lists every occurrence reaching a symbol, marking which come
// from test code so production usage can be told apart.
func (e *Engine) ReferencesDetailed(ctx context.Context, ref SymbolRef, limit int) ([]ReferenceDetail, error) {
	_ = ctx
	if e.Index == nil {
		return nil, fmt.Errorf("semantic index unavailable")
	}
	occs, err := e.Index.ReferencesTo(ref.ID, limit)
	if err != nil {
		return nil, err
	}
	out := make([]ReferenceDetail, 0, len(occs))
	for _, o := range occs {
		out = append(out, ReferenceDetail{
			Caller:   recordToHit(o.Caller),
			FilePath: o.FilePath,
			Line:     o.Line,
			CallType: string(o.CallType),
			FromTest: o.Roles.Has(semindex.RoleTest),
		})
	}
	return out, nil
}
