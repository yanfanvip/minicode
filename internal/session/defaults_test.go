package session

import (
	"path/filepath"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/db"
)

// What a fresh install gets before anyone opens the settings page.
//
// None of these tables are seeded by a migration, so the no-row branch of each
// getter is the effective default. That makes these defaults easy to change by
// accident - hence the test.

func freshDB(t *testing.T) *db.DB {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "defaults.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	return database
}

func TestMemoryDefaultsToEnabledWithBuiltinEmbedder(t *testing.T) {
	cfg, err := GetMemoryConfig(freshDB(t))
	if err != nil {
		t.Fatalf("get memory config: %v", err)
	}
	if !cfg.Enabled {
		t.Error("agentic memory should be on by default")
	}
	// The built-in embedder is the point: it needs no API key, so defaulting to
	// any other provider would default to something that cannot run.
	if cfg.EmbedProviderID != "local" {
		t.Errorf("embed provider = %q, want %q", cfg.EmbedProviderID, "local")
	}
}

func TestSearchDefaultsToEnabled(t *testing.T) {
	cfg, err := GetSearchConfig(freshDB(t))
	if err != nil {
		t.Fatalf("get search config: %v", err)
	}
	if !cfg.Enabled {
		t.Error("web search should be on by default")
	}
}

// An explicitly saved choice must survive - the defaults above apply only when
// nothing has been stored, so turning a feature off has to stick.
func TestStoredChoiceBeatsDefault(t *testing.T) {
	database := freshDB(t)

	// Memory is always forced on regardless of the stored flag.
	if err := SetMemoryConfig(database, &MemoryConfig{Enabled: false}); err != nil {
		t.Fatalf("set memory config: %v", err)
	}
	if cfg, err := GetMemoryConfig(database); err != nil {
		t.Fatalf("get memory config: %v", err)
	} else if !cfg.Enabled {
		t.Error("memory should always be forced on")
	}
	if cfg, err := GetMemoryConfig(database); err != nil {
		t.Fatalf("get memory config: %v", err)
	} else if cfg, want := MaskedMemoryConfig(cfg).Enabled, true; cfg != want {
		t.Errorf("masked memory enabled = %v, want %v", cfg, want)
	}

	if err := SetSearchConfig(database, &SearchConfig{Enabled: false}); err != nil {
		t.Fatalf("set search config: %v", err)
	}
	if cfg, err := GetSearchConfig(database); err != nil {
		t.Fatalf("get search config: %v", err)
	} else if cfg.Enabled {
		t.Error("search was turned off but read back as on")
	}
}

func TestMCPHasNoDefaultServer(t *testing.T) {
	cfg, err := GetMCPConfig(freshDB(t), "/tmp/ws")
	if err != nil {
		t.Fatalf("get mcp config: %v", err)
	}
	if cfg.Enabled {
		t.Error("MCP should not be enabled by default")
	}
	if cfg.Command != "" || cfg.Args != "" {
		t.Errorf("default MCP config names a server: command=%q args=%q", cfg.Command, cfg.Args)
	}
	// The conversion must not reintroduce a command either.
	if sc := cfg.ToServerConfig(); sc.Command != "" || len(sc.Args) != 0 {
		t.Errorf("ToServerConfig invented a server: command=%q args=%v", sc.Command, sc.Args)
	}
}
