package agent

import "testing"

func TestDowngradeReasoningMode(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"high", "medium"},
		{"medium", "low"},
		{"low", "off"},
		{"off", "off"},
		{"", "off"},
	}
	for _, tc := range tests {
		if got := downgradeReasoningMode(tc.in); got != tc.want {
			t.Errorf("downgradeReasoningMode(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestToolNeedsSerialExecution(t *testing.T) {
	if !toolNeedsSerialExecution("write") {
		t.Fatal("write should be serial")
	}
	if !toolNeedsSerialExecution("Bash") {
		t.Fatal("bash should be serial")
	}
	if toolNeedsSerialExecution("read") {
		t.Fatal("read should be parallel")
	}
}
