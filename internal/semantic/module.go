package semantic

import (
	"context"
	"fmt"
	"path"
	"sort"
	"strings"

	semindex "github.com/prasenjeet-symon/minicode/internal/semantic/index"
)

// Module scoping.
//
// "Which files make up the login module" is not a question about type precision;
// it is a question about grouping. The evidence needed is already indexed:
// symbols whose name or doc mentions the concept, the call edges around them, the
// directories they cluster in, and the files that import those directories. This
// combines those signals and, importantly, reports which of them fired for each
// file so the answer can be judged rather than trusted.

// ModuleEvidence explains why a file was included.
type ModuleEvidence struct {
	// Matched holds symbols in this file that matched the query directly.
	Matched []string `json:"matched,omitempty"`
	// CallsInto holds symbols in this file that call a matched symbol.
	CallsInto []string `json:"callsInto,omitempty"`
	// CalledBy holds symbols in this file that a matched symbol calls.
	CalledBy []string `json:"calledBy,omitempty"`
	// SameDir is set when the file merely shares a directory with a match.
	SameDir bool `json:"sameDir,omitempty"`
	// ImportsModule is set when the file imports a directory holding a match.
	ImportsModule bool `json:"importsModule,omitempty"`
}

// ModuleFile is one file attributed to the module, with its evidence.
type ModuleFile struct {
	FilePath string         `json:"filePath"`
	Package  string         `json:"package"`
	Score    int            `json:"score"`
	Evidence ModuleEvidence `json:"evidence"`
}

// ModuleResult is the aggregated answer.
type ModuleResult struct {
	Query string       `json:"query"`
	Files []ModuleFile `json:"files"`
	// Seeds are the symbols the query matched, which anchor everything else.
	Seeds []SymbolHit `json:"seeds"`
	// Truncated reports that the seed set hit its cap, so coverage is partial.
	Truncated bool `json:"truncated,omitempty"`
}

// Scores are deliberately coarse: this is a ranking heuristic, not a
// measurement, and small weight differences would imply precision it lacks.
const (
	scoreDirectMatch  = 100
	scoreCallEdge     = 25
	scoreSameDir      = 8
	scoreImportsModul = 4

	maxModuleSeeds = 40
)

// Module groups the files that make up a named area of the codebase.
func (e *Engine) Module(ctx context.Context, directory, query string, limit int) (*ModuleResult, error) {
	if e.Index == nil {
		return nil, fmt.Errorf("semantic index unavailable")
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("module query is required")
	}
	if limit <= 0 {
		limit = 25
	}

	seedRecs, err := e.Index.SearchSymbols(semindex.SearchFilter{
		Directory: directory,
		Text:      query,
		Limit:     maxModuleSeeds,
	})
	if err != nil {
		return nil, err
	}
	res := &ModuleResult{Query: query, Truncated: len(seedRecs) >= maxModuleSeeds}
	if len(seedRecs) == 0 {
		return res, nil
	}

	files := map[string]*ModuleFile{}
	ensure := func(filePath, pkg string) *ModuleFile {
		f, ok := files[filePath]
		if !ok {
			f = &ModuleFile{FilePath: filePath, Package: pkg}
			files[filePath] = f
		}
		return f
	}

	seedDirs := map[string]struct{}{}
	seedIDs := map[int64]struct{}{}
	for _, rec := range seedRecs {
		res.Seeds = append(res.Seeds, recordToHit(rec))
		seedIDs[rec.ID] = struct{}{}
		f := ensure(rec.FilePath, rec.Package)
		f.Score += scoreDirectMatch
		f.Evidence.Matched = appendUnique(f.Evidence.Matched, rec.Name)
		seedDirs[path.Dir(rec.FilePath)] = struct{}{}
	}

	// One hop of call edges in both directions: the callers of a matched symbol
	// are part of the story, and so is what it calls.
	for _, rec := range seedRecs {
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		_, callers, err := e.Index.CallersOf(rec.ID, 50)
		if err == nil {
			for _, c := range callers {
				if _, isSeed := seedIDs[c.ID]; isSeed {
					continue
				}
				f := ensure(c.FilePath, c.Package)
				f.Score += scoreCallEdge
				f.Evidence.CallsInto = appendUnique(f.Evidence.CallsInto, c.Name)
			}
		}
		_, callees, err := e.Index.CalleesOf(rec.ID, 50)
		if err == nil {
			for _, c := range callees {
				if _, isSeed := seedIDs[c.ID]; isSeed {
					continue
				}
				f := ensure(c.FilePath, c.Package)
				f.Score += scoreCallEdge
				f.Evidence.CalledBy = appendUnique(f.Evidence.CalledBy, c.Name)
			}
		}
	}

	// Directory cohesion, weighted low: sharing a directory is weak evidence on
	// its own, but it surfaces sibling files that have no edges yet.
	if sibs, err := e.Index.ListSymbolsByDirectory(directory, "", ""); err == nil {
		for _, s := range sibs {
			if _, inSeedDir := seedDirs[path.Dir(s.FilePath)]; !inSeedDir {
				continue
			}
			if _, already := files[s.FilePath]; already {
				continue
			}
			f := ensure(s.FilePath, s.Package)
			f.Score += scoreSameDir
			f.Evidence.SameDir = true
		}
	}

	// Files importing a seed directory are plausibly callers of the module.
	for _, f := range files {
		if len(f.Evidence.Matched) > 0 {
			continue
		}
		imports, err := e.Index.ListImports(directory, f.FilePath)
		if err != nil {
			continue
		}
		for _, imp := range imports {
			p := strings.Trim(strings.ReplaceAll(imp.ImportPath, "\\", "/"), "/")
			for dir := range seedDirs {
				if dir != "." && (p == dir || strings.HasSuffix(p, "/"+dir)) {
					f.Score += scoreImportsModul
					f.Evidence.ImportsModule = true
					break
				}
			}
		}
	}

	out := make([]ModuleFile, 0, len(files))
	for _, f := range files {
		out = append(out, *f)
	}
	// Highest score first, path as a tiebreak so results are reproducible.
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].FilePath < out[j].FilePath
	})
	if len(out) > limit {
		out = out[:limit]
		res.Truncated = true
	}
	res.Files = out
	return res, nil
}

func appendUnique(list []string, v string) []string {
	if v == "" {
		return list
	}
	for _, existing := range list {
		if existing == v {
			return list
		}
	}
	// Keep the evidence list short; it is for judging the result, not exhaustive.
	if len(list) >= 8 {
		return list
	}
	return append(list, v)
}
