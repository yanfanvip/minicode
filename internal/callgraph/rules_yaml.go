package callgraph

import (
	"embed"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// YAML-based vulnerability rule loading.
//
// Rules are stored per-language in the rules/ directory as YAML files.
// The built-in embedded rules serve as defaults; runtime rules under
// the data directory are loaded on top (not yet wired in).

// RuleYAML is the YAML representation of a vulnerability rule.
type RuleYAML struct {
	ID        string            `yaml:"id"`
	Title     string            `yaml:"title"`
	Severity  string            `yaml:"severity"`
	Why       string            `yaml:"why"`
	Queries   map[string]string `yaml:"queries"`
	NameGate  string            `yaml:"name_gate,omitempty"`
	MatchGate string            `yaml:"match_gate,omitempty"`
	Confirm   string            `yaml:"confirm,omitempty"`
}

// ruleFile is the structure of a single YAML rule file.
type ruleFile struct {
	Rules []RuleYAML `yaml:"rules"`
}

//go:embed rules/*.yaml
var builtinRulesFS embed.FS

// loadYAMLRules reads all .yaml files from the built-in rules directory.
func loadYAMLRules() []Rule {
	var out []Rule
	entries, err := builtinRulesFS.ReadDir("rules")
	if err != nil {
		slog.Warn("callgraph: no built-in rules directory", "err", err)
		return out
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") {
			continue
		}
		data, err := builtinRulesFS.ReadFile(filepath.Join("rules", e.Name()))
		if err != nil {
			slog.Warn("callgraph: skip rule file", "file", e.Name(), "err", err)
			continue
		}
		parsed, err := parseRuleYAML(data)
		if err != nil {
			slog.Warn("callgraph: parse rule file", "file", e.Name(), "err", err)
			continue
		}
		out = append(out, parsed...)
	}
	return out
}

// parseRuleYAML decodes one YAML rule file and converts each entry to a Rule.
func parseRuleYAML(data []byte) ([]Rule, error) {
	var rules []RuleYAML
	if err := yaml.Unmarshal(data, &rules); err != nil {
		return nil, fmt.Errorf("yaml unmarshal: %w", err)
	}
	out := make([]Rule, 0, len(rules))
	for _, ry := range rules {
		rule := Rule{
			ID:       ry.ID,
			Title:    ry.Title,
			Severity: Severity(ry.Severity),
			Why:      ry.Why,
			Queries:  ry.Queries,
			fromYAML: true,
		}
		if ry.NameGate != "" {
			re, err := regexp.Compile(ry.NameGate)
			if err != nil {
				slog.Warn("callgraph: invalid name_gate regex in rule, skipping gate",
					"rule", ry.ID, "regex", ry.NameGate, "err", err)
			} else {
				rule.NameGate = re
			}
		}
		if ry.MatchGate != "" {
			re, err := regexp.Compile(ry.MatchGate)
			if err != nil {
				slog.Warn("callgraph: invalid match_gate regex in rule, skipping gate",
					"rule", ry.ID, "regex", ry.MatchGate, "err", err)
			} else {
				matchGate := re
				prevConfirm := rule.Confirm
				rule.Confirm = func(v string) bool {
					if prevConfirm != nil && !prevConfirm(v) {
						return false
					}
					return matchGate.MatchString(v)
				}
			}
		}
		if ry.Confirm == "contains_sql_keyword" {
			prevConfirm := rule.Confirm
			rule.Confirm = func(v string) bool {
				if prevConfirm != nil && !prevConfirm(v) {
					return false
				}
				return containsSQLKeyword(v)
			}
		}
		if ry.Confirm == "looks_like_placeholder" {
			prevConfirm := rule.Confirm
			rule.Confirm = func(v string) bool {
				if prevConfirm != nil && !prevConfirm(v) {
					return false
				}
				return !looksLikePlaceholder(v)
			}
		}
		if rule.Confirm == nil {
			rule.Confirm = func(v string) bool { return true }
		}
		out = append(out, rule)
	}
	return out, nil
}

// loadRulesFromDir loads additional YAML rule files from a directory on disk.
func loadRulesFromDir(dir string) ([]Rule, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []Rule
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		parsed, err := parseRuleYAML(data)
		if err != nil {
			continue
		}
		out = append(out, parsed...)
	}
	return out, nil
}