package provider

import (
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/session"
)

func TestBuildEmbedder_Local(t *testing.T) {
	p, err := BuildEmbedder(&session.MemoryConfig{EmbedProviderID: "local"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.ID() != LocalEmbedderProvider {
		t.Fatalf("got provider %q", p.ID())
	}
}

func TestBuildEmbedder_OpenAIUsesDefaultModel(t *testing.T) {
	p, err := BuildEmbedder(&session.MemoryConfig{
		EmbedProviderID: "openai",
		EmbedAPIKey:     "sk-test",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if e, ok := p.(Embedder); !ok || e.EmbedModel() != "text-embedding-3-small" {
		t.Fatalf("unexpected embedder: %#v", p)
	}
}

func TestBuildEmbedder_OpenAIWithModel(t *testing.T) {
	p, err := BuildEmbedder(&session.MemoryConfig{
		EmbedProviderID: "openai",
		EmbedModel:      "text-embedding-3-small",
		EmbedAPIKey:     "sk-test",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if e, ok := p.(Embedder); !ok || e.EmbedModel() != "text-embedding-3-small" {
		t.Fatalf("unexpected embedder: %#v", p)
	}
}

func TestBuildEmbedder_UsesProviderConfig(t *testing.T) {
	p, err := BuildEmbedder(&session.MemoryConfig{
		EmbedProviderID: "openai",
		EmbedModel:      "text-embedding-3-small",
	}, map[string]*session.ProviderConfig{
		"openai": {ProviderID: "openai", APIKey: "sk-from-db"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if p == nil {
		t.Fatal("nil provider")
	}
}
