package session

import (
	"path/filepath"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/db"
)

func TestMCPConfigRoundTrip(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	dir := filepath.FromSlash("/home/user/project")
	cfg := &MCPConfig{
		Directory: dir,
		Enabled:   true,
		Command:   "ogden",
		Args:      "mcp serve",
		ExtraEnv:  "FOO=bar\nBAZ=qux",
	}
	if err := SetMCPConfig(database, cfg); err != nil {
		t.Fatal(err)
	}

	got, err := GetMCPConfig(database, dir)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Enabled {
		t.Fatal("expected enabled")
	}
	if got.Command != "ogden" {
		t.Fatalf("command = %q", got.Command)
	}
	if got.Args != "mcp serve" {
		t.Fatalf("args = %q", got.Args)
	}
	if got.ExtraEnv != "FOO=bar\nBAZ=qux" {
		t.Fatalf("extraEnv = %q", got.ExtraEnv)
	}

	serverCfg := got.ToServerConfig()
	if serverCfg.Command != "ogden" {
		t.Fatalf("server command = %q", serverCfg.Command)
	}
	if len(serverCfg.Args) != 2 || serverCfg.Args[0] != "mcp" {
		t.Fatalf("server args = %v", serverCfg.Args)
	}
	if len(serverCfg.Env) != 2 {
		t.Fatalf("server env = %v", serverCfg.Env)
	}
}

func TestDefaultMCPConfig(t *testing.T) {
	dir := "/tmp/ws"
	def := DefaultMCPConfig(dir)
	if def.Command != "ogden" || def.Args != "mcp" {
		t.Fatalf("defaults = %+v", def)
	}
	if def.Directory != dir {
		t.Fatalf("directory = %q", def.Directory)
	}
}
