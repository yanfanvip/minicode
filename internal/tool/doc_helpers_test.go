package tool

import "testing"

func TestDefaultExcerptChars(t *testing.T) {
	if defaultExcerptChars <= 0 {
		t.Fatalf("defaultExcerptChars must be positive, got %d", defaultExcerptChars)
	}
}

// contains reports whether s contains sub as a substring.
func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 || indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
