package tool

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// flexInt / flexInt64 unmarshal integers from JSON numbers or numeric strings.
// Models frequently quote numbers ("100") or emit float literals (100.0, 1e2)
// for fields the schema declares as numbers; plain int fields reject those
// payloads outright instead of accepting the value they clearly mean.
type flexInt int

func (f *flexInt) UnmarshalJSON(data []byte) error {
	n, err := parseFlexInt(data)
	if err != nil {
		return err
	}
	if int64(int(n)) != n {
		return fmt.Errorf("number out of range: %s", string(data))
	}
	*f = flexInt(n)
	return nil
}

type flexInt64 int64

func (f *flexInt64) UnmarshalJSON(data []byte) error {
	n, err := parseFlexInt(data)
	if err != nil {
		return err
	}
	*f = flexInt64(n)
	return nil
}

func parseFlexInt(data []byte) (int64, error) {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" {
		return 0, nil
	}
	if s[0] == '"' {
		var quoted string
		if err := json.Unmarshal(data, &quoted); err != nil {
			return 0, err
		}
		s = strings.TrimSpace(quoted)
		if s == "" {
			return 0, nil
		}
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n, nil
	}
	if fl, err := strconv.ParseFloat(s, 64); err == nil {
		if fl >= math.MaxInt64 || fl < math.MinInt64 {
			return 0, fmt.Errorf("number out of range: %s", string(data))
		}
		return int64(fl), nil
	}
	return 0, fmt.Errorf("must be a number, got %s", string(data))
}
