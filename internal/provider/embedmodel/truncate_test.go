package embedmodel

import "testing"

func TestTruncateInput(t *testing.T) {
	short := "hello"
	if got := TruncateInput(short); got != short {
		t.Fatalf("TruncateInput(short) = %q, want %q", got, short)
	}
	runes := make([]rune, MaxInputRunes+50)
	for i := range runes {
		runes[i] = '测'
	}
	got := TruncateInput(string(runes))
	if len([]rune(got)) != MaxInputRunes {
		t.Fatalf("TruncateInput length = %d, want %d", len([]rune(got)), MaxInputRunes)
	}
}
