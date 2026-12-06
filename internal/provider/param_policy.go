package provider

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ParamPolicy is a per-provider request body parameter policy for proxy
// endpoints that reject certain wire fields. Drop removes top-level keys from
// the serialized request body; Set overrides or adds keys with arbitrary JSON
// values (nested objects/arrays are allowed). Any parameter except the
// protected keys can be removed or re-valued.
type ParamPolicy struct {
	Drop []string       `json:"drop,omitempty"`
	Set  map[string]any `json:"set,omitempty"`
}

// ProtectedParamKeys are request body keys that a ParamPolicy may never touch.
var ProtectedParamKeys = map[string]bool{
	"messages": true,
	"stream":   true,
}

// ParamPolicySetter is implemented by providers that accept a ParamPolicy.
type ParamPolicySetter interface {
	SetParamPolicy(policy *ParamPolicy)
}

// ReasoningContextSetter is implemented by providers that accept the tri-state
// thinking-content replay control ("auto" | "on" | "off").
type ReasoningContextSetter interface {
	SetReasoningContext(mode string)
}

// HasParamPolicy reports whether the policy has any effect.
func (p *ParamPolicy) HasParamPolicy() bool {
	return p != nil && (len(p.Drop) > 0 || len(p.Set) > 0)
}

// ValidateParamPolicy checks policy keys: valid identifier shape, no
// duplicates, no protected keys, and no key both dropped and set.
func ValidateParamPolicy(p *ParamPolicy) error {
	if p == nil {
		return nil
	}
	seen := make(map[string]bool, len(p.Drop)+len(p.Set))
	for _, raw := range p.Drop {
		key := strings.TrimSpace(raw)
		if key == "" {
			return fmt.Errorf("param policy drop key must not be empty")
		}
		if !requestParamKeyRe.MatchString(key) {
			return fmt.Errorf("invalid param policy drop key %q", key)
		}
		if ProtectedParamKeys[key] {
			return fmt.Errorf("param policy cannot modify protected key %q", key)
		}
		if seen[key] {
			return fmt.Errorf("duplicate param policy drop key %q", key)
		}
		seen[key] = true
	}
	for raw := range p.Set {
		key := strings.TrimSpace(raw)
		if key == "" {
			return fmt.Errorf("param policy set key must not be empty")
		}
		if !requestParamKeyRe.MatchString(key) {
			return fmt.Errorf("invalid param policy set key %q", key)
		}
		if ProtectedParamKeys[key] {
			return fmt.Errorf("param policy cannot modify protected key %q", key)
		}
		if seen[key] {
			return fmt.Errorf("param policy key %q cannot be both dropped and set", key)
		}
		seen[key] = true
	}
	return nil
}

// NormalizeParamPolicy returns a copy with trimmed keys. Invalid policies
// return an error (same rules as ValidateParamPolicy).
func NormalizeParamPolicy(p *ParamPolicy) (*ParamPolicy, error) {
	if p == nil {
		return nil, nil
	}
	if err := ValidateParamPolicy(p); err != nil {
		return nil, err
	}
	out := &ParamPolicy{}
	if len(p.Drop) > 0 {
		out.Drop = make([]string, len(p.Drop))
		for i, raw := range p.Drop {
			out.Drop[i] = strings.TrimSpace(raw)
		}
	}
	if len(p.Set) > 0 {
		out.Set = make(map[string]any, len(p.Set))
		for raw, val := range p.Set {
			out.Set[strings.TrimSpace(raw)] = val
		}
	}
	return out, nil
}

// ParseParamPolicyJSON parses a stored policy. Empty/whitespace → nil.
func ParseParamPolicyJSON(raw string) (*ParamPolicy, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var p ParamPolicy
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return nil, fmt.Errorf("parse param policy: %w", err)
	}
	return &p, nil
}

// MarshalParamPolicyJSON serializes a policy for DB storage. Nil → empty string.
func MarshalParamPolicyJSON(p *ParamPolicy) (string, error) {
	if !p.HasParamPolicy() {
		return "", nil
	}
	out, err := json.Marshal(p)
	if err != nil {
		return "", fmt.Errorf("marshal param policy: %w", err)
	}
	return string(out), nil
}

// ApplyParamPolicy applies Drop then Set on the serialized request body JSON.
// A nil/empty policy returns the body unchanged.
func ApplyParamPolicy(bodyJSON []byte, policy *ParamPolicy) ([]byte, error) {
	if !policy.HasParamPolicy() {
		return bodyJSON, nil
	}
	var body map[string]any
	if err := json.Unmarshal(bodyJSON, &body); err != nil {
		return nil, fmt.Errorf("unmarshal request body for param policy: %w", err)
	}
	if body == nil {
		body = map[string]any{}
	}
	for _, raw := range policy.Drop {
		delete(body, strings.TrimSpace(raw))
	}
	for raw, val := range policy.Set {
		body[strings.TrimSpace(raw)] = val
	}
	out, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("remarshal request body: %w", err)
	}
	return out, nil
}
