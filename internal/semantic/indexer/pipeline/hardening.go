package pipeline

import (
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	semindex "github.com/prasenjeet-symon/minicode/internal/semantic/index"
)

// Post-build passes that make reachability less wrong.
//
// A syntax-derived call graph misses every edge it cannot see a name for. Each
// pass here either recovers a class of missing edges or marks a symbol as unsafe
// to declare unreachable. None of them make the graph sound; they shrink the set
// of confident mistakes.

// annotateReachability records interface implementations and address-taken
// symbols after symbols and calls are written.
//
// symMap may be a map the caller already loaded after the last write; pass nil to
// have it read here.
func (p *Pipeline) annotateReachability(directory string, extracted []*callgraph.FileSymbols, symMap map[semindex.SymbolKey]int64) error {
	if symMap == nil {
		loaded, err := p.Index.LoadSymbolMap(directory)
		if err != nil {
			return err
		}
		symMap = loaded
	}
	if len(symMap) == 0 {
		return nil
	}

	// methodsByType[pkg][Type] = set of method names declared on that type.
	methodsByType := map[string]map[string]map[string]struct{}{}
	idFor := func(pkg, name string) int64 { return symMap[semindex.SymbolKey{Package: pkg, Name: name}] }

	for key := range symMap {
		recv := callgraph.ReceiverName(key.Name)
		if recv == "" {
			continue
		}
		if methodsByType[key.Package] == nil {
			methodsByType[key.Package] = map[string]map[string]struct{}{}
		}
		if methodsByType[key.Package][recv] == nil {
			methodsByType[key.Package][recv] = map[string]struct{}{}
		}
		methodsByType[key.Package][recv][callgraph.MethodName(key.Name)] = struct{}{}
	}

	var relations []semindex.SymbolRelation
	var interfaceMethodIDs []int64

	for _, fs := range extracted {
		for _, iface := range fs.Interfaces {
			if len(iface.Methods) == 0 {
				continue
			}
			ifaceID := idFor(iface.Package, iface.Name)
			// Only types in the same package are considered. Cross-package matching
			// on names alone produced far too many coincidental hits to be useful.
			for typeName, have := range methodsByType[iface.Package] {
				if typeName == iface.Name {
					continue
				}
				if !hasAllMethods(have, iface.Methods) {
					continue
				}
				if typeID := idFor(iface.Package, typeName); typeID != 0 && ifaceID != 0 {
					relations = append(relations, semindex.SymbolRelation{
						Directory: directory, FromID: typeID, ToID: ifaceID,
						Kind: semindex.RelationImplementation,
					})
				}
				// Each satisfying method may be entered through the interface.
				for _, m := range iface.Methods {
					if id := idFor(iface.Package, typeName+"."+m); id != 0 {
						interfaceMethodIDs = append(interfaceMethodIDs, id)
					}
				}
			}
		}
	}

	if err := p.Index.UpsertRelationsBatch(relations); err != nil {
		return err
	}
	if err := p.Index.AddSymbolFlags(interfaceMethodIDs, semindex.FlagInterfaceMethod); err != nil {
		return err
	}

	// A symbol named without being called may be invoked indirectly later: passed
	// as a callback, registered against a route, stored in a table.
	addressTaken, err := p.Index.AddressTakenSymbolIDs(directory)
	if err != nil {
		return err
	}
	return p.Index.AddSymbolFlags(addressTaken, semindex.FlagAddressTaken)
}

func hasAllMethods(have map[string]struct{}, want []string) bool {
	for _, m := range want {
		if _, ok := have[m]; !ok {
			return false
		}
	}
	return true
}

// EntryPointPrefixes are name shapes that a framework or runtime invokes rather
// than project code, so their absence of callers means nothing.
var EntryPointPrefixes = []string{"Handle", "Serve", "New"}

// looksLikeEntryPoint is a deliberately conservative extra guard used when
// reporting candidates, not when building the graph.
func looksLikeEntryPoint(name string) bool {
	base := callgraph.MethodName(name)
	for _, p := range EntryPointPrefixes {
		if strings.HasPrefix(base, p) {
			return true
		}
	}
	return false
}
