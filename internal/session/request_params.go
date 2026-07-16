package session

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ParseRequestParamsJSON parses stored JSON. Empty/whitespace → empty map.
func ParseRequestParamsJSON(raw string) (map[string]any, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "null" {
		return map[string]any{}, nil
	}
	var params map[string]any
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&params); err != nil {
		return nil, fmt.Errorf("parse request_params: %w", err)
	}
	if params == nil {
		return map[string]any{}, nil
	}
	out := make(map[string]any, len(params))
	for key, val := range params {
		key = strings.TrimSpace(key)
		switch v := val.(type) {
		case []any:
			arr := make([]string, len(v))
			for i, item := range v {
				s, ok := item.(string)
				if !ok {
					return nil, fmt.Errorf("request param %q[%d] must be a string", key, i)
				}
				arr[i] = s
			}
			out[key] = arr
		case json.Number:
			f, err := v.Float64()
			if err != nil {
				return nil, fmt.Errorf("request param %q must be a valid number", key)
			}
			out[key] = f
		default:
			out[key] = val
		}
	}
	return out, nil
}

// MarshalRequestParamsJSON serializes params for DB storage.
func MarshalRequestParamsJSON(params map[string]any) (string, error) {
	if len(params) == 0 {
		return "", nil
	}
	b, err := json.Marshal(params)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
