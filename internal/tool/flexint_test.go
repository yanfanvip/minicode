package tool

import (
	"encoding/json"
	"testing"
)

func TestFlexIntAcceptsNumberForms(t *testing.T) {
	cases := []struct {
		raw  string
		want int
	}{
		{`100`, 100},
		{`0`, 0},
		{`-7`, -7},
		{`100.0`, 100},
		{`1e2`, 100},
		{`"100"`, 100},
		{`" 100 "`, 100},
		{`"-7"`, -7},
		{`""`, 0},
		{`null`, 0},
	}
	for _, tc := range cases {
		var got struct {
			N flexInt `json:"n"`
		}
		if err := json.Unmarshal([]byte(`{"n":`+tc.raw+`}`), &got); err != nil {
			t.Fatalf("n=%s: unexpected error: %v", tc.raw, err)
		}
		if int(got.N) != tc.want {
			t.Fatalf("n=%s: got %d, want %d", tc.raw, got.N, tc.want)
		}
	}
}

func TestFlexIntRejectsNonNumbers(t *testing.T) {
	for _, raw := range []string{`"abc"`, `true`, `[1]`, `{}`, `"12abc"`} {
		var got struct {
			N flexInt `json:"n"`
		}
		if err := json.Unmarshal([]byte(`{"n":`+raw+`}`), &got); err == nil {
			t.Fatalf("n=%s: expected an error", raw)
		}
	}
}

func TestFlexInt64AcceptsNumberForms(t *testing.T) {
	cases := []struct {
		raw  string
		want int64
	}{
		{`1234567890123`, 1234567890123},
		{`"1234567890123"`, 1234567890123},
		{`42.0`, 42},
	}
	for _, tc := range cases {
		var got struct {
			N flexInt64 `json:"n"`
		}
		if err := json.Unmarshal([]byte(`{"n":`+tc.raw+`}`), &got); err != nil {
			t.Fatalf("n=%s: unexpected error: %v", tc.raw, err)
		}
		if int64(got.N) != tc.want {
			t.Fatalf("n=%s: got %d, want %d", tc.raw, got.N, tc.want)
		}
	}
}

func TestFlexIntRejectsNonIntegerFloatsAndSpecials(t *testing.T) {
	// 非整浮点、NaN/Inf、越界大数都必须拒绝；NaN 曾静默转 MinInt64。
	for _, raw := range []string{`42.5`, `0.5`, `"42.5"`, `"NaN"`, `"Infinity"`, `"Inf"`, `9223372036854775808`, `12345678901234567890123`} {
		var got struct {
			N flexInt `json:"n"`
		}
		if err := json.Unmarshal([]byte(`{"n":`+raw+`}`), &got); err == nil {
			t.Fatalf("n=%s: expected an error, got %d", raw, got.N)
		}
	}
}

func TestFlexIntAcceptsIntegralFloatStrings(t *testing.T) {
	for _, raw := range []string{`42.0`, `"42.0"`, `"1e2"`} {
		var got struct {
			N flexInt `json:"n"`
		}
		if err := json.Unmarshal([]byte(`{"n":`+raw+`}`), &got); err != nil {
			t.Fatalf("n=%s: unexpected error: %v", raw, err)
		}
		want := 100
		if raw == `42.0` || raw == `"42.0"` {
			want = 42
		}
		if int(got.N) != want {
			t.Fatalf("n=%s: got %d, want %d", raw, got.N, want)
		}
	}
}

func TestFlexBoolForms(t *testing.T) {
	cases := []struct {
		raw  string
		want bool
	}{
		{`true`, true},
		{`false`, false},
		{`"true"`, true},
		{`"TRUE"`, true},
		{`"1"`, true},
		{`1`, true},
		{`0`, false},
		{`"0"`, false},
		{`null`, false},
		{`""`, false},
	}
	for _, tc := range cases {
		var got struct {
			B flexBool `json:"b"`
		}
		if err := json.Unmarshal([]byte(`{"b":`+tc.raw+`}`), &got); err != nil {
			t.Fatalf("b=%s: unexpected error: %v", tc.raw, err)
		}
		if bool(got.B) != tc.want {
			t.Fatalf("b=%s: got %v, want %v", tc.raw, bool(got.B), tc.want)
		}
	}
	for _, raw := range []string{`"abc"`, `2`, `[1]`, `{}`} {
		var got struct {
			B flexBool `json:"b"`
		}
		if err := json.Unmarshal([]byte(`{"b":`+raw+`}`), &got); err == nil {
			t.Fatalf("b=%s: expected an error", raw)
		}
	}
}

func TestFlexStringForms(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{`"abc"`, "abc"},
		{`123`, "123"},
		{`"123"`, "123"},
		{`true`, "true"},
		{`42.5`, "42.5"},
		{`null`, ""},
		{`""`, ""},
	}
	for _, tc := range cases {
		var got struct {
			S flexString `json:"s"`
		}
		if err := json.Unmarshal([]byte(`{"s":`+tc.raw+`}`), &got); err != nil {
			t.Fatalf("s=%s: unexpected error: %v", tc.raw, err)
		}
		if string(got.S) != tc.want {
			t.Fatalf("s=%s: got %q, want %q", tc.raw, string(got.S), tc.want)
		}
	}
	for _, raw := range []string{`{"a":1}`, `[1]`} {
		var got struct {
			S flexString `json:"s"`
		}
		if err := json.Unmarshal([]byte(`{"s":`+raw+`}`), &got); err == nil {
			t.Fatalf("s=%s: expected an error", raw)
		}
	}
}

func TestFlexIntListSingleValueAndArray(t *testing.T) {
	cases := []struct {
		raw  string
		want []int
	}{
		{`[1,2]`, []int{1, 2}},
		{`3`, []int{3}},
		{`"3"`, []int{3}},
		{`[]`, []int{}},
		{`null`, nil},
	}
	for _, tc := range cases {
		var got struct {
			L flexIntList `json:"l"`
		}
		if err := json.Unmarshal([]byte(`{"l":`+tc.raw+`}`), &got); err != nil {
			t.Fatalf("l=%s: unexpected error: %v", tc.raw, err)
		}
		if len(got.L) != len(tc.want) {
			t.Fatalf("l=%s: got %v, want %v", tc.raw, got.L, tc.want)
		}
		for i := range tc.want {
			if int(got.L[i]) != tc.want[i] {
				t.Fatalf("l=%s: got %v, want %v", tc.raw, got.L, tc.want)
			}
		}
	}
	for _, raw := range []string{`"abc"`, `{}`} {
		var got struct {
			L flexIntList `json:"l"`
		}
		if err := json.Unmarshal([]byte(`{"l":`+raw+`}`), &got); err == nil {
			t.Fatalf("l=%s: expected an error", raw)
		}
	}
}

func TestFlexStringListSingleValueAndArray(t *testing.T) {
	cases := []struct {
		raw  string
		want []string
	}{
		{`["a","b"]`, []string{"a", "b"}},
		{`"a"`, []string{"a"}},
		{`[1,2]`, []string{"1", "2"}},
		{`null`, nil},
	}
	for _, tc := range cases {
		var got struct {
			L flexStringList `json:"l"`
		}
		if err := json.Unmarshal([]byte(`{"l":`+tc.raw+`}`), &got); err != nil {
			t.Fatalf("l=%s: unexpected error: %v", tc.raw, err)
		}
		if len(got.L) != len(tc.want) {
			t.Fatalf("l=%s: got %v, want %v", tc.raw, got.L, tc.want)
		}
		for i := range tc.want {
			if got.L[i] != tc.want[i] {
				t.Fatalf("l=%s: got %v, want %v", tc.raw, got.L, tc.want)
			}
		}
	}
}
