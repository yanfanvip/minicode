package backend

import (
	"strings"
	"testing"
)

// Backends are opt-in: without EnableEnv everything is off, naming a backend
// turns exactly that one on, and an explicit disable always wins over enable.
func TestDisabled_DefaultOffAndPrecedence(t *testing.T) {
	t.Setenv(DisableEnv, "")
	t.Setenv(EnableEnv, "")

	if off, why := Disabled("go-types"); !off {
		t.Error("backends must be off by default")
	} else if why == "" {
		t.Error("the default-off reason must say it was a choice, not a failure")
	}

	t.Setenv(EnableEnv, "all")
	for _, name := range []string{"go-types", "ts-compiler", "py-symtable", "clang"} {
		if off, _ := Disabled(name); off {
			t.Errorf("%s should run when EnableEnv=all", name)
		}
	}

	t.Setenv(EnableEnv, "go-types")
	if off, _ := Disabled("go-types"); off {
		t.Error("named backend should be enabled")
	}
	if off, _ := Disabled("clang"); !off {
		t.Error("unnamed backend should stay off")
	}

	// Explicit disable wins over enable.
	t.Setenv(DisableEnv, "go-types")
	if off, why := Disabled("go-types"); !off {
		t.Error("disable must win over enable")
	} else if !strings.Contains(why, DisableEnv) {
		t.Errorf("reason should name %s, got %q", DisableEnv, why)
	}
}
