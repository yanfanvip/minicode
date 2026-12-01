package provider

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// BuiltinSamplingKeys are sampling-related wire fields with dedicated semantics.
var BuiltinSamplingKeys = map[string]bool{
	"temperature":       true,
	"top_p":             true,
	"min_p":             true,
	"frequency_penalty": true,
	"presence_penalty":  true,
}

// ReservedRequestKeys must never be overwritten by user RequestParams.
var ReservedRequestKeys = map[string]bool{
	"model":                   true,
	"messages":                true,
	"tools":                   true,
	"stream":                  true,
	"stream_options":          true,
	"system":                  true,
	"metadata":                true,
	"input":                   true,
	"max_tokens":              true,
	"max_completion_tokens":   true,
	"reasoning":               true,
	"reasoning_effort":        true,
	"reasoning_format":        true,
	"thinking":                true,
	"enable_thinking":         true,
	"reasoning_budget_tokens": true,
	"chat_template_kwargs":    true,
	"cache_control":           true,
}

var requestParamKeyRe = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

// ValidateRequestParams checks user-provided request params for save/API use.
func ValidateRequestParams(params map[string]any) error {
	if params == nil {
		return nil
	}
	seen := make(map[string]struct{}, len(params))
	for key, val := range params {
		key = strings.TrimSpace(key)
		if key == "" {
			return fmt.Errorf("request param key must not be empty")
		}
		if !requestParamKeyRe.MatchString(key) {
			return fmt.Errorf("invalid request param key %q", key)
		}
		if _, dup := seen[key]; dup {
			return fmt.Errorf("duplicate request param key %q", key)
		}
		seen[key] = struct{}{}
		if ReservedRequestKeys[key] {
			return fmt.Errorf("request param key %q is reserved", key)
		}
		if err := validateRequestParamValue(key, val); err != nil {
			return err
		}
	}
	return nil
}

func validateRequestParamValue(key string, val any) error {
	switch v := val.(type) {
	case string:
		return nil
	case float64:
		return nil
	case json.Number:
		if _, err := v.Float64(); err != nil {
			return fmt.Errorf("request param %q must be a valid number", key)
		}
		return nil
	case int, int32, int64, float32:
		return nil
	case []any:
		for i, item := range v {
			if _, ok := item.(string); !ok {
				return fmt.Errorf("request param %q[%d] must be a string", key, i)
			}
		}
		return nil
	case []string:
		return nil
	case nil:
		return fmt.Errorf("request param %q value must not be null", key)
	default:
		return fmt.Errorf("request param %q must be string, number, or string array", key)
	}
}

// NormalizeRequestParams returns a copy with trimmed keys and canonical value types.
// Invalid params return an error (same rules as ValidateRequestParams).
func NormalizeRequestParams(params map[string]any) (map[string]any, error) {
	if params == nil {
		return map[string]any{}, nil
	}
	if err := ValidateRequestParams(params); err != nil {
		return nil, err
	}
	out := make(map[string]any, len(params))
	for key, val := range params {
		key = strings.TrimSpace(key)
		switch v := val.(type) {
		case []any:
			arr := make([]string, len(v))
			for i, item := range v {
				arr[i] = item.(string)
			}
			out[key] = arr
		case json.Number:
			f, _ := v.Float64()
			out[key] = f
		case int:
			out[key] = float64(v)
		case int32:
			out[key] = float64(v)
		case int64:
			out[key] = float64(v)
		case float32:
			out[key] = float64(v)
		default:
			out[key] = val
		}
	}
	return out, nil
}

// ApplyBuiltinSamplingToRequest copies builtin sampling keys from RequestParams
// onto typed StreamRequest fields when present (so omitempty/typed path stays consistent).
func ApplyBuiltinSamplingToRequest(req *StreamRequest) {
	if req == nil || len(req.RequestParams) == 0 {
		return
	}
	if v, ok := asFloat(req.RequestParams["temperature"]); ok {
		req.Temperature = v
	}
	if v, ok := asFloat(req.RequestParams["frequency_penalty"]); ok {
		req.FrequencyPenalty = v
	}
	if v, ok := asFloat(req.RequestParams["presence_penalty"]); ok {
		req.PresencePenalty = v
	}
}

func asFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int32:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}

// MergeRequestBody unmarshals a typed JSON body, merges RequestParams (skipping
// reserved keys), and returns the merged JSON. Reserved keys already in the body
// are never overwritten.
func MergeRequestBody(bodyJSON []byte, params map[string]any) ([]byte, error) {
	if len(params) == 0 {
		return bodyJSON, nil
	}
	var body map[string]any
	if err := json.Unmarshal(bodyJSON, &body); err != nil {
		return nil, fmt.Errorf("unmarshal request body: %w", err)
	}
	if body == nil {
		body = map[string]any{}
	}
	for key, val := range params {
		if ReservedRequestKeys[key] {
			continue
		}
		body[key] = val
	}
	out, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("remarshal request body: %w", err)
	}
	return out, nil
}
