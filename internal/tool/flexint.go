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
//
// 兼容策略（与 schema integer 语义一致）：
//   - 接受：JSON 数字、数值字符串（"100"）、整值浮点（100.0 / 1e2）、空串/null → 0；
//   - 拒绝：非整浮点（42.5）、NaN/Inf（静默转 MinInt64 的陷阱）、越界大数、其余类型。
type flexInt int

func (f *flexInt) UnmarshalJSON(data []byte) error {
	n, err := parseFlexInt(data)
	if err != nil {
		return err
	}
	if int64(int(n)) != n {
		return fmt.Errorf("数字超出范围: %s", string(data))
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

// flexBool unmarshal booleans from JSON bools, 0/1 numbers and common string
// spellings ("true"/"false"/"1"/"0", case-insensitive). Models often wrap
// booleans as strings; plain bool fields reject those payloads.
type flexBool bool

func (f *flexBool) UnmarshalJSON(data []byte) error {
	b, err := parseFlexBool(data)
	if err != nil {
		return err
	}
	*f = flexBool(b)
	return nil
}

// flexString unmarshal strings from JSON strings verbatim, and coerces bare
// numbers/booleans to their textual form. Object/array payloads are rejected.
// 用于 id/keyword 等短标识字段：模型偶发把纯数字 id 不加引号发出。
type flexString string

func (f *flexString) UnmarshalJSON(data []byte) error {
	s, err := parseFlexString(data)
	if err != nil {
		return err
	}
	*f = flexString(s)
	return nil
}

// flexIntList unmarshal an integer array, or a single integer value treated as
// a one-element array. Models often collapse single-element arrays.
type flexIntList []flexInt

func (l *flexIntList) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" {
		*l = nil
		return nil
	}
	var items []flexInt
	if s[0] == '[' {
		if err := json.Unmarshal(data, &items); err != nil {
			return err
		}
		*l = items
		return nil
	}
	var one flexInt
	if err := json.Unmarshal(data, &one); err != nil {
		return fmt.Errorf("应为整数数组或单个整数: %s", s)
	}
	*l = flexIntList{one}
	return nil
}

// flexStringList unmarshal a string array, or a single string treated as a
// one-element array.
type flexStringList []string

func (l *flexStringList) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" {
		*l = nil
		return nil
	}
	if s[0] == '[' {
		var items []flexString
		if err := json.Unmarshal(data, &items); err != nil {
			return err
		}
		out := make([]string, len(items))
		for i, it := range items {
			out[i] = string(it)
		}
		*l = out
		return nil
	}
	one, err := parseFlexString(data)
	if err != nil {
		return fmt.Errorf("应为字符串数组或单个字符串: %s", s)
	}
	*l = flexStringList{one}
	return nil
}

func parseFlexInt(data []byte) (int64, error) {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" {
		return 0, nil
	}
	if s[0] == '"' {
		var val string
		if err := json.Unmarshal(data, &val); err != nil {
			return 0, err
		}
		s = strings.TrimSpace(val)
		if s == "" {
			return 0, nil
		}
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n, nil
	}
	if fl, err := strconv.ParseFloat(s, 64); err == nil {
		// NaN/Inf 逃过范围比较后 int64(fl) 是未定义值（NaN → MinInt64），
		// 必须显式拒绝；非整浮点与 schema integer 语义不符，拒绝让模型重发。
		if math.IsNaN(fl) || math.IsInf(fl, 0) {
			return 0, fmt.Errorf("应为整数，得到 %s", s)
		}
		if fl >= math.MaxInt64 || fl < math.MinInt64 {
			return 0, fmt.Errorf("数字超出范围: %s", string(data))
		}
		if fl != math.Trunc(fl) {
			return 0, fmt.Errorf("应为整数，得到 %s", s)
		}
		return int64(fl), nil
	}
	return 0, fmt.Errorf("应为整数，得到 %s", s)
}

func parseFlexBool(data []byte) (bool, error) {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" {
		return false, nil
	}
	if s[0] == '"' {
		var val string
		if err := json.Unmarshal(data, &val); err != nil {
			return false, err
		}
		s = strings.TrimSpace(val)
	}
	switch strings.ToLower(s) {
	case "true", "1":
		return true, nil
	case "false", "0", "":
		return false, nil
	}
	return false, fmt.Errorf("应为布尔值（true/false），得到 %s", string(data))
}

func parseFlexString(data []byte) (string, error) {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" {
		return "", nil
	}
	switch s[0] {
	case '"':
		var val string
		if err := json.Unmarshal(data, &val); err != nil {
			return "", err
		}
		return val, nil
	case '{', '[':
		return "", fmt.Errorf("应为字符串，得到 %s", s)
	}
	// 数字/布尔字面量转文本（模型把数字 id 不加引号发出的场景）
	if _, err := parseFlexBool(data); err == nil {
		return s, nil
	}
	if fl, err := strconv.ParseFloat(s, 64); err == nil && !math.IsNaN(fl) && !math.IsInf(fl, 0) {
		return s, nil
	}
	return "", fmt.Errorf("应为字符串，得到 %s", s)
}
