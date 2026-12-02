package agent

import (
	"testing"
)

func TestTokenCalibrator_LearnsAndSmooths(t *testing.T) {
	c := newTokenCalibrator()
	if got := c.Scale("m"); got != 1 {
		t.Fatalf("initial scale = %v, want 1", got)
	}

	c.Observe("m", 10_000, 20_000) // first sample sets the scale directly
	if got := c.Scale("m"); got < 1.99 || got > 2.01 {
		t.Fatalf("scale after first sample = %v, want 2", got)
	}

	c.Observe("m", 10_000, 10_000) // EMA: 2*0.7 + 1*0.3 = 1.7
	if got := c.Scale("m"); got < 1.69 || got > 1.71 {
		t.Fatalf("scale after EMA = %v, want 1.7", got)
	}

	// Different models calibrate independently.
	if got := c.Scale("other"); got != 1 {
		t.Fatalf("unrelated model scale = %v, want 1", got)
	}
}

func TestTokenCalibrator_ClampsAndIgnoresNoise(t *testing.T) {
	c := newTokenCalibrator()
	c.Observe("m", 10_000, 5_000_000) // ratio 500 → clamped to 3
	if got := c.Scale("m"); got != tokenCalibMaxScale {
		t.Fatalf("scale = %v, want clamp %v", got, tokenCalibMaxScale)
	}
	c.Observe("m", 10_000, 0) // no actual → ignored, stays 3
	if got := c.Scale("m"); got != tokenCalibMaxScale {
		t.Fatalf("scale = %v after zero actual, want %v", got, tokenCalibMaxScale)
	}

	n := newTokenCalibrator()
	n.Observe("tiny", 500, 4_000) // noisy small sample → ignored
	if got := n.Scale("tiny"); got != 1 {
		t.Fatalf("scale = %v after tiny sample, want 1", got)
	}
}

func TestMatchContextLengthError(t *testing.T) {
	cases := []struct {
		name      string
		err       string
		wantOK    bool
		wantLimit int
	}{
		{"openai classic", "This model's maximum context length is 8192 tokens. However, your messages resulted in 145000 tokens.", true, 8192},
		{"context_length_exceeded", "Error code: 400 - context_length_exceeded", true, 0},
		{"prompt too long", "prompt is too long: 20000 tokens requested", true, 0},
		{"context window stated", "the context window of this model is 32768 tokens", true, 32768},
		{"too many tokens", "too many tokens in request", true, 0},
		{"unrelated 400", "invalid api key", false, 0},
		{"big number alone is not overflow", "messages resulted in 999999 tokens", false, 0},
		{"implausible limit ignored", "maximum context length is 42 tokens", true, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			limit, ok := MatchContextLengthError(tc.err)
			if ok != tc.wantOK || limit != tc.wantLimit {
				t.Fatalf("MatchContextLengthError(%q) = (%d, %v), want (%d, %v)",
					tc.err, limit, ok, tc.wantLimit, tc.wantOK)
			}
		})
	}
}

func TestLearnedWindowStore(t *testing.T) {
	s := &learnedWindowStore{m: map[string]int{}}
	if got := s.Get("m"); got != 0 {
		t.Fatalf("empty store = %d, want 0", got)
	}
	s.Observe("m", 128_000)
	s.Observe("m", 32_000) // smallest observed limit wins
	s.Observe("m", 64_000)
	if got := s.Get("m"); got != 32_000 {
		t.Fatalf("learned limit = %d, want 32000", got)
	}
	s.Observe("m", 0) // ignored
	if got := s.Get("m"); got != 32_000 {
		t.Fatalf("learned limit after zero = %d, want 32000", got)
	}
}
