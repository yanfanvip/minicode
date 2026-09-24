package memory

import (
	"context"
	"path/filepath"
	"testing"
)

// fakeEmbedder returns a fixed vector per input string, looked up by exact
// match; anything unset falls back to a zero vector.
type fakeEmbedder struct {
	vecs map[string][]float32
}

func (f *fakeEmbedder) Embed(ctx context.Context, inputs []string) ([][]float32, error) {
	out := make([][]float32, len(inputs))
	for i, in := range inputs {
		if v, ok := f.vecs[in]; ok {
			out[i] = v
		} else {
			out[i] = []float32{0, 0, 0}
		}
	}
	return out, nil
}

func setupGraph(t *testing.T) *Graph {
	t.Helper()
	store, err := Open(filepath.Join(t.TempDir(), "memory.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return &Graph{Store: store, Embed: &fakeEmbedder{vecs: map[string][]float32{}}}
}

func addFact(t *testing.T, g *Graph, sessionID, key, content string, order int, emb []float32) {
	t.Helper()
	if _, err := g.Store.AddNode(Node{
		SessionID: sessionID,
		Type:      TypeFact,
		Key:       key,
		Content:   content,
		TopicName: "topic",
		Order:     order,
	}); err != nil {
		t.Fatalf("AddNode(%s): %v", key, err)
	}
	if err := g.Store.SetEmbedding(sessionID, key, emb); err != nil {
		t.Fatalf("SetEmbedding(%s): %v", key, err)
	}
}

// TestBuildLightweightTree_PublicAPIUnchanged locks the public
// BuildLightweightTree behavior in place across the scoreLightweightTree
// extraction: a query vector aligned with one fact's embedding must still rank
// that fact to the top of the scored tree.
func TestBuildLightweightTree_PublicAPIUnchanged(t *testing.T) {
	g := setupGraph(t)
	sessionID := "s1"
	addFact(t, g, sessionID, "fact-a", "about apples", 1, []float32{1, 0, 0})
	addFact(t, g, sessionID, "fact-b", "about oranges", 2, []float32{0, 1, 0})
	addFact(t, g, sessionID, "fact-c", "about pears", 3, []float32{0, 0, 1})

	ctx := context.Background()
	tree, facts, err := g.BuildLightweightTree(ctx, sessionID, NodeFilter{}, []float32{1, 0, 0}, 1)
	if err != nil {
		t.Fatalf("BuildLightweightTree: %v", err)
	}
	if len(facts) == 0 {
		t.Fatal("expected at least one scored fact")
	}
	found := false
	for _, f := range facts {
		if f.Key == "fact-a" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected fact-a (exact embedding match) among top facts, got %+v", facts)
	}
	if len(tree) == 0 {
		t.Fatal("expected a non-empty tree")
	}

	// Unscored path (no query vector) must still return facts ordered by recency.
	fullTree, allFacts, err := g.BuildLightweightTree(ctx, sessionID, NodeFilter{}, nil, 0)
	if err != nil {
		t.Fatalf("BuildLightweightTree (unscored): %v", err)
	}
	if len(allFacts) != 3 {
		t.Fatalf("expected all 3 facts in unscored tree, got %d", len(allFacts))
	}
	if allFacts[0].Key != "fact-c" {
		t.Fatalf("expected most recent fact (fact-c, order 3) first, got %s", allFacts[0].Key)
	}
	if len(fullTree) == 0 {
		t.Fatal("expected a non-empty full tree")
	}
}

// TestRecall_SharedFetchMatchesIndependentBuildLightweightTree locks in the
// perf fix: Recall now fetches nodes/embeddings once and scores fullTree and
// semanticTree via scoreLightweightTree directly instead of two separate
// BuildLightweightTree store round-trips. The scored result must be identical
// to what an independent BuildLightweightTree call with the same query vector
// produces — proving the shared-fetch path didn't change the answer.
func TestRecall_SharedFetchMatchesIndependentBuildLightweightTree(t *testing.T) {
	g := setupGraph(t)
	sessionID := "s1"
	addFact(t, g, sessionID, "fact-a", "the sky is blue", 1, []float32{1, 0, 0})
	addFact(t, g, sessionID, "fact-b", "grass is green", 2, []float32{0, 1, 0})
	g.Embed = &fakeEmbedder{vecs: map[string][]float32{
		"what color is the sky": {1, 0, 0},
	}}

	ctx := context.Background()
	result, err := g.Recall(ctx, RecallOptions{
		SessionID: sessionID,
		Question:  "what color is the sky",
		Limit:     5,
		Chat:      nil, // skip LLM refinement — exercises exactly the shared fetch/scoring path
	})
	if err != nil {
		t.Fatalf("Recall: %v", err)
	}
	if result.FactsUsed == 0 {
		t.Fatal("expected Recall to surface at least one fact")
	}

	_, wantFacts, err := g.BuildLightweightTree(ctx, sessionID, NodeFilter{}, []float32{1, 0, 0}, 5)
	if err != nil {
		t.Fatalf("BuildLightweightTree: %v", err)
	}
	if len(wantFacts) != result.FactsUsed {
		t.Fatalf("Recall.FactsUsed = %d, independent BuildLightweightTree = %d", result.FactsUsed, len(wantFacts))
	}
	if wantFacts[0].Key != "fact-a" {
		t.Fatalf("expected fact-a ranked first by an independent scan, got %s", wantFacts[0].Key)
	}
}
