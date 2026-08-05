package callgraph

import (
	"testing"

	"github.com/odvcencio/gotreesitter/grammars"
)

// A query that fails to compile silently disables its stage, so every registered
// rule is compiled here against its own grammar. Node names differ between
// grammars (TypeScript's required_parameter does not exist in JavaScript), which
// makes this the only reliable way to know the rules are live.
func TestScopeRules_AllQueriesCompile(t *testing.T) {
	sampleFor := map[string]string{
		"go":         "main.go",
		"typescript": "main.ts",
		"tsx":        "main.tsx",
		"javascript": "main.js",
		"python":     "main.py",
		"c":          "main.c",
		"cpp":        "main.cpp",
		"cuda":       "main.cu",
		"c_sharp":    "main.cs",
		"csharp":     "main.cs",
		"java":       "Main.java",
		"rust":       "main.rs",
	}

	if len(scopeRulesByLang) == 0 {
		t.Fatal("no scope rules registered")
	}

	for langName, rules := range scopeRulesByLang {
		sample, ok := sampleFor[langName]
		if !ok {
			t.Errorf("language %q has scope rules but no sample filename in this test", langName)
			continue
		}
		entry := grammars.DetectLanguage(sample)
		if entry == nil {
			t.Errorf("no grammar detected for %q via %q", langName, sample)
			continue
		}
		if entry.Name != langName {
			t.Logf("note: %q detected as grammar %q", sample, entry.Name)
		}
		lang := entry.Language()

		for _, q := range []struct {
			field string
			query string
		}{
			{"Scopes", rules.Scopes},
			{"Locals", rules.Locals},
			{"Refs", rules.Refs},
			{"Qualified", rules.Qualified},
			{"Imports", rules.Imports},
			{"SelfBindings", rules.SelfBindings},
			{"Writes", rules.Writes},
			{"Members", rules.Members},
			{"Chains", rules.Chains},
		} {
			if q.query == "" {
				continue
			}
			if _, err := cachedQuery(langName, q.query, lang); err != nil {
				t.Errorf("%s.%s failed to compile: %v", langName, q.field, err)
			}
		}
	}
}

// The tags queries are the other half of extraction and must compile too.
func TestTagsQueries_Compile(t *testing.T) {
	cases := []struct {
		sample string
		query  string
	}{
		{"main.go", goTagsQuery},
			{"main.go", goReceiverQuery},
			{"main.rs", rustTagsQuery},
			{"main.rs", rustImplMethodQuery},
			{"main.py", pythonTagsQuery},
			{"main.js", javascriptTagsQuery},
			{"main.ts", typescriptTagsQuery},
	}
	for _, c := range cases {
		entry := grammars.DetectLanguage(c.sample)
		if entry == nil {
			t.Errorf("no grammar for %s", c.sample)
			continue
		}
		if _, err := cachedQuery(entry.Name, c.query, entry.Language()); err != nil {
			t.Errorf("tags query for %s failed to compile: %v", c.sample, err)
		}
	}
}
