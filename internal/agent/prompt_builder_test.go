package agent

import (
	"strings"
	"testing"
)

func TestSubstituteProjectIndexWhenAgentMD(t *testing.T) {
	full := "header\n\n" + projectIndexPrompt("chat") + "\n## 规则"
	out := substituteProjectIndexWhenAgentMD(full, "chat", true)
	if out == full {
		t.Fatal("expected substitution when AGENT.md present")
	}
	if !strings.Contains(out, "AGENT.md") || !strings.Contains(out, "## 规则") {
		t.Fatalf("unexpected output: %q", out)
	}
	unchanged := substituteProjectIndexWhenAgentMD(full, "breakdown", true)
	if unchanged != full {
		t.Fatal("breakdown should not substitute project index")
	}
}
