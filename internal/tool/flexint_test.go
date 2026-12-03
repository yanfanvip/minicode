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
