package callgraph

import (
	"sync"

	gts "github.com/odvcencio/gotreesitter"
)

// Tree-sitter object reuse.
//
// gotreesitter objects differ in how far they can be shared:
//
//   - *gts.Query is read-only once compiled, so a single instance per
//     (language, query) pair is cached and shared by every goroutine.
//   - *gts.Tagger owns a *gts.Parser plus a match buffer it reuses across
//     calls, and *gts.Parser keeps scratch/arena state between parses. Neither
//     is safe for concurrent use, so both are pooled and lent to one goroutine
//     at a time.
//
// Building these per file cost roughly 1ms and 6.2k allocations for a 17KB Go
// file, which is pure overhead once the same query is used for every file of a
// language.

type tsKey struct {
	lang  string
	query string
}

var (
	queryCache  sync.Map // tsKey -> *gts.Query
	taggerPools sync.Map // tsKey -> *sync.Pool of *gts.Tagger
	parserPools sync.Map // language name -> *sync.Pool of *gts.Parser
)

// cachedQuery compiles query at most once per (langName, query) and shares the
// compiled result across goroutines.
func cachedQuery(langName, query string, lang *gts.Language) (*gts.Query, error) {
	key := tsKey{lang: langName, query: query}
	if q, ok := queryCache.Load(key); ok {
		return q.(*gts.Query), nil
	}
	q, err := gts.NewQuery(query, lang)
	if err != nil {
		return nil, err
	}
	// A concurrent first use may have compiled the same query; keep one winner.
	actual, _ := queryCache.LoadOrStore(key, q)
	return actual.(*gts.Query), nil
}

func poolFor(store *sync.Map, key any) *sync.Pool {
	if p, ok := store.Load(key); ok {
		return p.(*sync.Pool)
	}
	p, _ := store.LoadOrStore(key, &sync.Pool{})
	return p.(*sync.Pool)
}

// withTagger lends a tagger for (langName, query) to fn. The tagger is
// exclusively the caller's until fn returns.
func withTagger(langName, query string, lang *gts.Language, fn func(*gts.Tagger) error) error {
	pool := poolFor(&taggerPools, tsKey{lang: langName, query: query})
	tagger, _ := pool.Get().(*gts.Tagger)
	if tagger == nil {
		// sync.Pool.New cannot report failure, so taggers are built here where
		// the compile error can be returned to the caller.
		var err error
		tagger, err = gts.NewTagger(lang, query)
		if err != nil {
			return err
		}
	}
	defer pool.Put(tagger)
	return fn(tagger)
}

// withTree parses src once using a pooled parser and hands the tree to fn,
// releasing it afterwards. fn is skipped when src does not produce a root node,
// which leaves the caller's partially built result untouched.
func withTree(langName string, lang *gts.Language, src []byte, fn func(*gts.Tree) error) error {
	if len(src) == 0 {
		return nil
	}
	pool := poolFor(&parserPools, langName)
	parser, _ := pool.Get().(*gts.Parser)
	if parser == nil {
		parser = gts.NewParser(lang)
	}
	defer pool.Put(parser)

	tree, err := parser.Parse(src)
	if err != nil {
		return err
	}
	if tree == nil {
		return nil
	}
	defer tree.Release()
	if tree.RootNode() == nil {
		return nil
	}
	return fn(tree)
}

// ClearPools releases parser and tagger arenas that were grown to peak
// during a build.  Call this after the last extraction pass and before
// runtime.GC to let the OS reclaim the memory.  Pools will lazily
// re-populate on the next extraction run.
func ClearPools() {
	// Parser pools: keyed by language name.
	parserPools.Range(func(key, value any) bool {
		pool := value.(*sync.Pool)
		pool.Put(nil) // signal GC to drain
		parserPools.Delete(key)
		return true
	})
	// Tagger pools: keyed by (lang, query).
	taggerPools.Range(func(key, value any) bool {
		pool := value.(*sync.Pool)
		pool.Put(nil)
		taggerPools.Delete(key)
		return true
	})
}
