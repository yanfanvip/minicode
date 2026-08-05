package callgraph

import (
	"regexp"
	"strings"

	gts "github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars"
)

// Syntax-decidable finding rules.
//
// These cover what a syntax tree can settle on its own: a literal where a
// credential belongs, a query assembled by concatenation, verification switched
// off. Anything that depends on where a value came from — the taint-class issues,
// injection and XSS among them — is out of reach without data flow and is
// deliberately not attempted, because a rule that cannot see a value's origin can
// only guess. A match here is evidence to look at, not a verdict.

// Severity of a finding.
type Severity string

const (
	SeverityHigh   Severity = "high"
	SeverityMedium Severity = "medium"
	SeverityLow    Severity = "low"
)

// Rule is one syntax pattern worth reporting.
type Rule struct {
	ID       string
	Title    string
	Severity Severity
	// Queries is the per-language tree-sitter pattern. Each must capture @match
	// (the node to report) and may capture @name (an identifier the rule gates on).
	Queries map[string]string
	// NameGate is an optional regex the @name capture must match.
	NameGate *regexp.Regexp
	// Confirm re-checks the captured text for what a query cannot express, such as
	// whether a literal actually looks like a secret.
	Confirm func(captured string) bool
	// Why tells the reader what to verify, since a syntax match is not proof.
	Why string
	// fromYAML marks rules loaded from YAML files. These are self-contained and
	// must not fall back to hardcoded gate maps.
	fromYAML bool
}

// Finding is one rule match at a source position.
type Finding struct {
	RuleID   string   `json:"ruleId"`
	Title    string   `json:"title"`
	Severity Severity `json:"severity"`
	FilePath string   `json:"filePath"`
	Line     int      `json:"line"`
	Excerpt  string   `json:"excerpt,omitempty"`
	Why      string   `json:"why"`
}

var credentialNames = regexp.MustCompile(`(?i)(password|passwd|secret|api_?key|apikey|token|credential|private_?key|access_?key)`)

// looksLikePlaceholder filters literals that are plainly not real secrets, which
// is most of what a naive pattern would otherwise report.
func looksLikePlaceholder(v string) bool {
	t := strings.Trim(strings.TrimSpace(v), "\"'`")
	if len(t) < 8 {
		return true
	}
	lower := strings.ToLower(t)
	for _, marker := range []string{
		"example", "changeme", "placeholder", "your_", "xxx", "todo", "dummy",
		"test", "sample", "redacted", "<", "${", "getenv", "%s", "%v",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	// A value with almost no variety is a template, not a key.
	distinct := map[rune]struct{}{}
	for _, r := range t {
		distinct[r] = struct{}{}
	}
	return len(distinct) < 5
}

func containsSQLKeyword(v string) bool {
	lower := strings.ToLower(v)
	for _, kw := range []string{"select ", "insert ", "update ", "delete ", "drop ", " from ", " where ", " values "} {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

var builtinRules = []Rule{
	{
		ID:       "hardcoded-credential",
		Title:    "疑似硬编码凭据",
		Severity: SeverityHigh,
		Why:      "凭据应来自环境变量或密钥管理而非源码字面量；请确认这不是占位值",
		Confirm:  func(v string) bool { return !looksLikePlaceholder(v) },
		Queries: map[string]string{
			"go": `
(const_spec name: (identifier) @name value: (expression_list (interpreted_string_literal) @match))
(var_spec name: (identifier) @name value: (expression_list (interpreted_string_literal) @match))
(short_var_declaration
  left: (expression_list (identifier) @name)
  right: (expression_list (interpreted_string_literal) @match))
`,
			"python": `
(assignment left: (identifier) @name right: (string) @match)
`,
			"typescript": `
(variable_declarator name: (identifier) @name value: (string) @match)
(pair key: (property_identifier) @name value: (string) @match)
`,
			"javascript": `
(variable_declarator name: (identifier) @name value: (string) @match)
(pair key: (property_identifier) @name value: (string) @match)
`,
		},
	},
	{
		ID: "verification-disabled",
		// Covers more than TLS: the same flag name switches off WebSocket Origin
		// checking, which is CSRF protection rather than certificate validation.
		Title:    "安全校验被显式关闭（TLS 证书或 WebSocket Origin）",
		Severity: SeverityHigh,
		Why:      "关闭校验使连接可被中间人或跨站请求利用；若确为本地场景所需，应由配置开关控制而非写死",
		Queries: map[string]string{
			"go": `
(keyed_element (literal_element (identifier) @name) (literal_element (true) @match))
`,
			"python": `
(keyword_argument name: (identifier) @name value: (false) @match)
`,
			"typescript": `
(pair key: (property_identifier) @name value: (false) @match)
`,
			"javascript": `
(pair key: (property_identifier) @name value: (false) @match)
`,
		},
	},
	{
		ID:       "query-built-by-concatenation",
		Title:    "SQL 语句由字符串拼接构造",
		Severity: SeverityMedium,
		Why:      "拼接是注入的前提，但是否可被利用取决于拼进来的值是否受外部控制——这需要数据流分析才能判定，此处只报告形态",
		Confirm:  containsSQLKeyword,
		Queries: map[string]string{
			"go": `
(binary_expression left: (interpreted_string_literal) @match)
`,
			"python": `
(binary_operator left: (string) @match)
`,
			"typescript": `
(binary_expression left: (string) @match)
`,
			"javascript": `
(binary_expression left: (string) @match)
`,
		},
	},
	{
		ID:       "weak-hash",
		Title:    "使用已被削弱的哈希算法",
		Severity: SeverityMedium,
		Why:      "MD5/SHA1 不适用于口令或签名；若仅作非安全用途的校验和则可忽略",
		Queries: map[string]string{
			"go": `
(selector_expression operand: (identifier) @name field: (field_identifier) @match)
`,
			"python": `
(call function: (attribute object: (identifier) @name attribute: (identifier) @match))
`,
		},
	},
}

// ruleNameGate constrains a rule to the identifiers it is actually about, so a
// pattern as broad as "a literal assigned to something" only fires where it means
// something.
var ruleNameGate = map[string]*regexp.Regexp{
	"hardcoded-credential":  credentialNames,
	"verification-disabled": regexp.MustCompile(`(?i)(insecureskipverify|rejectunauthorized|check_hostname|verify)`),
	"weak-hash":             regexp.MustCompile(`(?i)^(md5|sha1|hashlib|crypto)$`),
}

// ruleMatchGate constrains the captured node as well, where the name alone is too
// weak a signal.
var ruleMatchGate = map[string]*regexp.Regexp{
	"weak-hash": regexp.MustCompile(`(?i)^(md5|sha1|new)$`),
}

// Combined rule set: YAML-loaded rules + hardcoded rules.
// YAML rules are loaded first; hardcoded rules provide backward compatibility.
var yamlRules []Rule

func init() {
	yamlRules = loadYAMLRules()
}

// ScanRules runs the vulnerability rules over one already-parsed file.
func ScanRules(relPath string, src []byte, entry *grammars.LangEntry, tree *gts.Tree) []Finding {
	if entry == nil || tree == nil || tree.RootNode() == nil {
		return nil
	}
	lang := entry.Language()
	var out []Finding

	allRules := yamlRules
	// Append hardcoded rules for backward compatibility (YAML rules take precedence).
	for _, r := range builtinRules {
		dup := false
		for _, yr := range allRules {
			if yr.ID == r.ID {
				dup = true
				break
			}
		}
		if !dup {
			allRules = append(allRules, r)
		}
	}

	for _, rule := range allRules {
		query, ok := rule.Queries[entry.Name]
		if !ok || strings.TrimSpace(query) == "" {
			continue
		}
		q, err := cachedQuery(entry.Name, query, lang)
		if err != nil {
			continue
		}
		nameGate := rule.NameGate
		if nameGate == nil && !rule.fromYAML {
			nameGate = ruleNameGate[rule.ID]
		}
		matchGate := ruleMatchGate[rule.ID]
		if rule.fromYAML {
			matchGate = nil // YAML rules encode match_gate in Confirm
		}

		for _, m := range q.Execute(tree) {
			var name, matched string
			var line int
			for _, c := range m.Captures {
				switch c.Name {
				case "name":
					name = c.Node.Text(src)
				case "match":
					matched = c.Node.Text(src)
					line = int(c.Node.StartPoint().Row) + 1
				}
			}
			if matched == "" {
				continue
			}
			if nameGate != nil && !nameGate.MatchString(name) {
				continue
			}
			if matchGate != nil && !matchGate.MatchString(matched) {
				continue
			}
			if rule.Confirm != nil && !rule.Confirm(matched) {
				continue
			}
			out = append(out, Finding{
				RuleID:   rule.ID,
				Title:    rule.Title,
				Severity: rule.Severity,
				FilePath: relPath,
				Line:     line,
				Excerpt:  truncateSignature(strings.TrimSpace(matched)),
				Why:      rule.Why,
			})
		}
	}
	return out
}

// ScanFileRules parses one file and runs the rules over it.
func ScanFileRules(absPath, root string) ([]Finding, error) {
	entry := grammars.DetectLanguage(absPath)
	if entry == nil {
		return nil, nil
	}
	src, skip, err := readSourceFile(absPath)
	if err != nil || skip {
		return nil, err
	}
	rel := relativeTo(root, absPath)
	var out []Finding
	err = withTree(entry.Name, entry.Language(), src, func(tree *gts.Tree) error {
		out = ScanRules(rel, src, entry, tree)
		return nil
	})
	return out, err
}

// RuleCatalog lists the built-in and YAML rules, so a caller can show what is and
// is not covered rather than implying the set is complete.
func RuleCatalog() []Rule {
	combined := append([]Rule(nil), yamlRules...)
	return append(combined, builtinRules...)
}
