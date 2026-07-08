package mcp

import "testing"

func TestServerEntryTransportKind(t *testing.T) {
	stdio := ServerEntry{Command: "npx", Args: []string{"-y", "pkg"}}
	if stdio.TransportKind() != TransportStdio {
		t.Fatalf("expected stdio, got %s", stdio.TransportKind())
	}
	remote := ServerEntry{URL: "https://example.com/mcp"}
	if remote.TransportKind() != TransportAuto {
		t.Fatalf("expected auto, got %s", remote.TransportKind())
	}
	sse := ServerEntry{URL: "https://example.com/sse", Type: "sse"}
	if sse.TransportKind() != TransportSSE {
		t.Fatalf("expected sse, got %s", sse.TransportKind())
	}
}

func TestServerEntryValid(t *testing.T) {
	if !(ServerEntry{Command: "npx"}).Valid() {
		t.Fatal("stdio with command should be valid")
	}
	if (ServerEntry{Command: ""}).Valid() {
		t.Fatal("stdio without command should be invalid")
	}
	if !(ServerEntry{URL: "https://example.com/mcp"}).Valid() {
		t.Fatal("remote with url should be valid")
	}
	if (ServerEntry{URL: "not-a-url"}).Valid() {
		t.Fatal("invalid url should be rejected")
	}
}

func TestStripInvalidServers_KeepsRemote(t *testing.T) {
	cfg := &FileConfig{
		MCPServers: map[string]ServerEntry{
			"remote": {URL: "https://example.com/mcp"},
			"bad":    {},
		},
	}
	cfg.StripInvalidServers()
	if _, ok := cfg.MCPServers["remote"]; !ok {
		t.Fatal("remote entry should be kept")
	}
	if _, ok := cfg.MCPServers["bad"]; ok {
		t.Fatal("invalid entry should be removed")
	}
}
