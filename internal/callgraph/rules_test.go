package callgraph

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/odvcencio/gotreesitter/grammars"
)

func detectForTest(name string) *grammars.LangEntry {
	return grammars.DetectLanguage(name)
}

func scanSource(t *testing.T, name, src string) []Finding {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := ScanFileRules(p, dir)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func ruleIDs(findings []Finding) map[string]int {
	out := map[string]int{}
	for _, f := range findings {
		out[f.RuleID]++
	}
	return out
}

// A rule that fires on every string literal assigned to a plausibly-named
// variable would be useless, so the placeholder filter is the load-bearing part.
func TestRules_HardcodedCredential(t *testing.T) {
	got := ruleIDs(scanSource(t, "a.go", `package app

const apiKey = "sk_live_9f3Xq2Lm8Zt4Wv6Bn1Kd"
const examplePassword = "changeme"
const shortToken = "abc"
var tmpl = "%s"
var secretFromEnv = "${VAULT_SECRET}"
var unrelated = "just some ordinary sentence here"
`))
	if got["hardcoded-credential"] != 1 {
		t.Errorf("expected exactly the real key to be reported, got %v", got)
	}
}

func TestRules_VerificationDisabled(t *testing.T) {
	got := ruleIDs(scanSource(t, "a.go", `package app

type opts struct {
	InsecureSkipVerify bool
	Timeout            bool
}

func mk() *opts {
	return &opts{InsecureSkipVerify: true, Timeout: true}
}
`))
	if got["verification-disabled"] != 1 {
		t.Errorf("expected one verification-disabled finding, got %v", got)
	}
}

// Concatenation only matters where the literal actually looks like a statement.
func TestRules_QueryConcatenationNeedsSQLShape(t *testing.T) {
	got := ruleIDs(scanSource(t, "a.go", `package app

func q(id string) string {
	return "SELECT * FROM users WHERE id = " + id
}

func greet(name string) string {
	return "hello " + name
}
`))
	if got["query-built-by-concatenation"] != 1 {
		t.Errorf("expected only the SQL-shaped concatenation, got %v", got)
	}
}

func TestRules_WeakHash(t *testing.T) {
	got := ruleIDs(scanSource(t, "a.go", `package app

import (
	"crypto/md5"
	"crypto/sha256"
)

func a() any { return md5.New() }
func b() any { return sha256.New() }
`))
	if got["weak-hash"] != 1 {
		t.Errorf("expected md5 reported and sha256 ignored, got %v", got)
	}
}

// Every finding must carry a position and an explanation, since a syntax match is
// a lead the reader has to confirm.
func TestRules_FindingsAreActionable(t *testing.T) {
	findings := scanSource(t, "a.go", `package app

const apiKey = "sk_live_9f3Xq2Lm8Zt4Wv6Bn1Kd"
`)
	if len(findings) == 0 {
		t.Fatal("expected a finding")
	}
	for _, f := range findings {
		if f.Line <= 0 {
			t.Errorf("%s has no line number", f.RuleID)
		}
		if f.Why == "" {
			t.Errorf("%s has no explanation", f.RuleID)
		}
		if f.Severity == "" {
			t.Errorf("%s has no severity", f.RuleID)
		}
	}
}

// Rule queries must compile for every language they claim to support; a failure
// is silent and would disable the rule.
func TestRules_AllQueriesCompile(t *testing.T) {
	samples := map[string]string{
		"go": "a.go", "python": "a.py", "typescript": "a.ts", "javascript": "a.js",
	}
	for _, rule := range RuleCatalog() {
		for lang, query := range rule.Queries {
			sample, ok := samples[lang]
			if !ok {
				t.Errorf("rule %s targets %q with no sample in this test", rule.ID, lang)
				continue
			}
			entry := detectForTest(sample)

			if entry == nil {
				t.Errorf("no grammar for %s", sample)
				continue
			}
			if _, err := cachedQuery(lang, query, entry.Language()); err != nil {
				t.Errorf("rule %s query for %s failed to compile: %v", rule.ID, lang, err)
			}
		}
	}
}

// ── JS/TS 专用规则测试 ──────────────────────────────────────────

func TestRules_XSSInnerHTML_JS(t *testing.T) {
	got := ruleIDs(scanSource(t, "a.js", `
function bad() {
  document.getElementById("x").innerHTML = "<b>user</b>";
}
`))
	if got["xss-innerhtml"] != 1 {
		t.Errorf("expected 1 innerHTML finding, got %v", got)
	}
}

func TestRules_XSSInnerHTML_TS(t *testing.T) {
	got := ruleIDs(scanSource(t, "a.ts", `
function bad(el: HTMLElement, val: string) {
  el.outerHTML = val;
}
`))
	if got["xss-innerhtml"] != 1 {
		t.Errorf("expected 1 outerHTML finding, got %v", got)
	}
}

func TestRules_DangerouslySetInnerHTML(t *testing.T) {
	got := ruleIDs(scanSource(t, "a.ts", `
const el = { dangerouslySetInnerHTML: {__html: "<b>bold</b>"} };
`))
	if got["dangerously-set-innerhtml"] != 1 {
		t.Errorf("expected 1 dangerouslySetInnerHTML finding, got %v", got)
	}
}

func TestRules_EvalUsage(t *testing.T) {
	got := ruleIDs(scanSource(t, "a.js", `
function bad(x) {
  return eval(x);
}
function alsoBad(x) {
  return new Function(x);
}
`))
	if got["eval-usage"] != 2 {
		t.Errorf("expected 2 eval findings (eval + Function), got %v", got)
	}
}

func TestRules_DocumentWrite(t *testing.T) {
	got := ruleIDs(scanSource(t, "a.js", `
function bad() {
  document.write("<b>user</b>");
}
`))
	if got["document-write-usage"] != 1 {
		t.Errorf("expected 1 document.write finding, got %v", got)
	}
}

func TestRules_UnsafeRegex(t *testing.T) {
	got := ruleIDs(scanSource(t, "a.js", `
function bad(input) {
  return new RegExp(input);
}
`))
	if got["unsafe-regex-construction"] != 1 {
		t.Errorf("expected 1 unsafe regex finding, got %v", got)
	}
}

func TestRules_PrototypePollution(t *testing.T) {
	got := ruleIDs(scanSource(t, "a.js", `
function bad(target) {
  target["__proto__"] = {x: 1};
}
`))
	if got["prototype-pollution"] != 1 {
		t.Errorf("expected 1 prototype pollution finding, got %v", got)
	}
}