package semantic

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// Package-level architecture views.
//
// The import table already held everything needed for these; what was missing was
// any query over it as a graph. Cycles, coupling and layer violations are all
// package-graph properties, not symbol properties, so they live here rather than
// in the symbol queries.

// DependencyClass separates what a package depends on.
type DependencyClass string

const (
	// DepInternal is another package inside this workspace.
	DepInternal DependencyClass = "internal"
	// DepStdlib is the language's standard library.
	DepStdlib DependencyClass = "stdlib"
	// DepExternal is a third-party module.
	DepExternal DependencyClass = "external"
)

// PackageNode is one package with its coupling numbers.
type PackageNode struct {
	Package string `json:"package"`
	// DependsOn lists workspace packages this one imports.
	DependsOn []string `json:"dependsOn,omitempty"`
	// FanIn is how many workspace packages import this one, FanOut how many it
	// imports. High fan-in with low fan-out is a leaf utility; the reverse is a
	// coordinator, and both being high is the shape that resists change.
	FanIn  int `json:"fanIn"`
	FanOut int `json:"fanOut"`
	// Counts of each dependency class, so a package's external surface is visible.
	StdlibCount   int `json:"stdlibCount"`
	ExternalCount int `json:"externalCount"`
}

// DependencyCycle is a set of packages that mutually depend on each other.
type DependencyCycle struct {
	Packages []string `json:"packages"`
}

// ArchitectureResult is the package graph plus what is notable about it.
type ArchitectureResult struct {
	Packages []PackageNode     `json:"packages"`
	Cycles   []DependencyCycle `json:"cycles"`
	// MostDependedOn and MostDepending are the coupling extremes, which is usually
	// where an architecture question actually starts.
	MostDependedOn []string `json:"mostDependedOn,omitempty"`
	MostDepending  []string `json:"mostDepending,omitempty"`
	Limitations    []string `json:"limitations"`
}

var architectureLimitations = []string{
	"依赖关系来自 import 语句，运行期注入/反射构造的依赖不可见",
	"包粒度：同包内的分层违规看不出来",
	"外部模块只按 import 路径判定，未解析模块版本或传递依赖",
}

// Architecture builds the package dependency graph for a workspace.
func (e *Engine) Architecture(ctx context.Context, directory string) (*ArchitectureResult, error) {
	_ = ctx
	if e.Index == nil {
		return nil, fmt.Errorf("semantic index unavailable")
	}

	pkgImports, err := e.Index.LoadPackageImports(directory)
	if err != nil {
		return nil, err
	}
	pkgDirs, err := e.Index.LoadPackageDirs(directory)
	if err != nil {
		return nil, err
	}
	stdlibPaths, err := e.Index.StdlibImportPaths(directory)
	if err != nil {
		return nil, err
	}

	// An import resolves to a workspace package when some indexed directory is a
	// suffix of it; that is the same rule call resolution uses.
	resolve := func(path string) (string, DependencyClass) {
		p := strings.Trim(strings.ReplaceAll(path, "\\", "/"), "/")
		best, bestLen := "", -1
		for dir, pkg := range pkgDirs {
			if dir == "" {
				continue
			}
			if p == dir || strings.HasSuffix(p, "/"+dir) {
				if len(dir) > bestLen {
					best, bestLen = pkg, len(dir)
				}
			}
		}
		if best != "" {
			return best, DepInternal
		}
		if _, ok := stdlibPaths[path]; ok {
			return "", DepStdlib
		}
		return "", DepExternal
	}

	nodes := map[string]*PackageNode{}
	node := func(pkg string) *PackageNode {
		n, ok := nodes[pkg]
		if !ok {
			n = &PackageNode{Package: pkg}
			nodes[pkg] = n
		}
		return n
	}
	for pkg := range pkgImports {
		node(pkg)
	}

	adj := map[string][]string{}
	for pkg, paths := range pkgImports {
		n := node(pkg)
		seen := map[string]struct{}{}
		for _, path := range paths {
			target, class := resolve(path)
			switch class {
			case DepStdlib:
				n.StdlibCount++
			case DepExternal:
				n.ExternalCount++
			case DepInternal:
				if target == pkg {
					continue // a package importing its own directory is not an edge
				}
				if _, dup := seen[target]; dup {
					continue
				}
				seen[target] = struct{}{}
				n.DependsOn = append(n.DependsOn, target)
				adj[pkg] = append(adj[pkg], target)
				node(target).FanIn++
			}
		}
		sort.Strings(n.DependsOn)
		n.FanOut = len(n.DependsOn)
	}

	out := &ArchitectureResult{Limitations: architectureLimitations}
	for _, n := range nodes {
		out.Packages = append(out.Packages, *n)
	}
	sort.Slice(out.Packages, func(i, j int) bool {
		if out.Packages[i].FanIn != out.Packages[j].FanIn {
			return out.Packages[i].FanIn > out.Packages[j].FanIn
		}
		return out.Packages[i].Package < out.Packages[j].Package
	})

	for i, n := range out.Packages {
		if i >= 5 || n.FanIn == 0 {
			break
		}
		out.MostDependedOn = append(out.MostDependedOn, fmt.Sprintf("%s (fan-in %d)", n.Package, n.FanIn))
	}
	byFanOut := append([]PackageNode(nil), out.Packages...)
	sort.Slice(byFanOut, func(i, j int) bool {
		if byFanOut[i].FanOut != byFanOut[j].FanOut {
			return byFanOut[i].FanOut > byFanOut[j].FanOut
		}
		return byFanOut[i].Package < byFanOut[j].Package
	})
	for i, n := range byFanOut {
		if i >= 5 || n.FanOut == 0 {
			break
		}
		out.MostDepending = append(out.MostDepending, fmt.Sprintf("%s (fan-out %d)", n.Package, n.FanOut))
	}

	out.Cycles = findCycles(adj)
	return out, nil
}

// findCycles returns the strongly connected components of size > 1, plus any
// self-loop, using Tarjan's algorithm.
func findCycles(adj map[string][]string) []DependencyCycle {
	var order []string
	for pkg := range adj {
		order = append(order, pkg)
	}
	// Deterministic iteration so the same graph always reports the same cycles.
	sort.Strings(order)

	index := map[string]int{}
	low := map[string]int{}
	onStack := map[string]bool{}
	var stack []string
	next := 0
	var cycles []DependencyCycle

	var strongConnect func(v string)
	strongConnect = func(v string) {
		index[v] = next
		low[v] = next
		next++
		stack = append(stack, v)
		onStack[v] = true

		neighbours := append([]string(nil), adj[v]...)
		sort.Strings(neighbours)
		for _, w := range neighbours {
			if _, seen := index[w]; !seen {
				strongConnect(w)
				if low[w] < low[v] {
					low[v] = low[w]
				}
			} else if onStack[w] {
				if index[w] < low[v] {
					low[v] = index[w]
				}
			}
		}

		if low[v] != index[v] {
			return
		}
		var component []string
		for {
			w := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			onStack[w] = false
			component = append(component, w)
			if w == v {
				break
			}
		}
		if len(component) > 1 {
			sort.Strings(component)
			cycles = append(cycles, DependencyCycle{Packages: component})
			return
		}
		// A single node is only a cycle if it imports itself.
		for _, w := range adj[v] {
			if w == v {
				cycles = append(cycles, DependencyCycle{Packages: []string{v}})
				return
			}
		}
	}

	for _, pkg := range order {
		if _, seen := index[pkg]; !seen {
			strongConnect(pkg)
		}
	}
	sort.Slice(cycles, func(i, j int) bool {
		return strings.Join(cycles[i].Packages, ",") < strings.Join(cycles[j].Packages, ",")
	})
	return cycles
}
