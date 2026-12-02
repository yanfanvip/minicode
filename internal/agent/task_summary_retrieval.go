package agent

import (
	"context"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/paths"
	"github.com/prasenjeet-symon/minicode/internal/provider"
	"github.com/prasenjeet-symon/minicode/internal/provider/embedmodel"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

// textEmbedder is the minimal embedding surface needed to rank task summaries
// by semantic relevance (satisfied by provider.LocalEmbedder).
type textEmbedder interface {
	Embed(ctx context.Context, inputs []string) ([][]float32, error)
}

const (
	// taskSummaryCandidates is how many recent task summaries are fetched from
	// the store before relevance ranking.
	taskSummaryCandidates = 12
	// taskSummaryTopK is how many ranked summaries make it into L1.
	taskSummaryTopK = 3
	// taskSummaryMinScore is the cosine-similarity floor. Summaries unrelated to
	// the current question are dropped entirely instead of being injected as
	// noise.
	taskSummaryMinScore = 0.25
	// taskSummaryEmbedTimeout bounds the embedding batch so a slow embedder can
	// never stall the turn — failure falls back to recency order.
	taskSummaryEmbedTimeout = 5 * time.Second
	// taskSummaryDocChars caps each embedded summary document.
	taskSummaryDocChars = 600
)

// embedderModelReady reports whether the local embedding model is already
// materialized on disk. Embed() lazily downloads the model on first use and
// LocalEmbedder.init caches its error permanently (once.Do), so a first-use
// download failure in the request path would poison the shared embedder.
// Gating on the on-disk model avoids ever triggering that download here.
func embedderModelReady() bool {
	_, err := os.Stat(filepath.Join(paths.EmbedModelDir(), embedmodel.ModelFileName))
	return err == nil
}

// currentTaskSummaryQuery returns the current user question used to rank task
// summaries from other sessions.
func currentTaskSummaryQuery(messages []*session.MessageWithParts) string {
	return extractLastUserText(messages)
}

// selectRelevantTaskSummaries ranks candidate task summaries by cosine
// similarity to the current question and keeps the top-K above a relevance
// floor (minScore; <=0 falls back to taskSummaryMinScore). When no embedder
// is available (or embedding fails) it falls back to the old behavior: the
// most recent summaries in recency order.
func selectRelevantTaskSummaries(ctx context.Context, emb textEmbedder, query string, recents []*session.Session, minScore float64) []*session.Session {
	if minScore <= 0 || minScore > 1 {
		minScore = taskSummaryMinScore
	}
	if len(recents) == 0 {
		return nil
	}
	if emb == nil || query == "" {
		return recencyTopK(recents, taskSummaryTopK)
	}

	inputs := make([]string, 0, len(recents)+1)
	inputs = append(inputs, query)
	for _, r := range recents {
		doc := r.Title + "\n" + r.TaskSummary
		if len(doc) > taskSummaryDocChars {
			doc = doc[:taskSummaryDocChars]
		}
		inputs = append(inputs, doc)
	}

	embedCtx, cancel := context.WithTimeout(ctx, taskSummaryEmbedTimeout)
	defer cancel()
	vecs, err := emb.Embed(embedCtx, inputs)
	if err != nil || len(vecs) != len(inputs) {
		slog.Warn("task summary relevance ranking unavailable, falling back to recency", "err", err)
		return recencyTopK(recents, taskSummaryTopK)
	}

	type scored struct {
		sess  *session.Session
		score float64
	}
	var ranked []scored
	for i, r := range recents {
		score := cosineSimilarity(vecs[0], vecs[i+1])
		if score >= minScore {
			ranked = append(ranked, scored{r, score})
		}
	}
	if len(ranked) == 0 {
		// Nothing is related to the current question — inject nothing rather
		// than wasting tokens on irrelevant task context.
		return nil
	}
	// Insertion sort by score descending (candidate list is tiny).
	for i := 1; i < len(ranked); i++ {
		for j := i; j > 0 && ranked[j].score > ranked[j-1].score; j-- {
			ranked[j], ranked[j-1] = ranked[j-1], ranked[j]
		}
	}
	if len(ranked) > taskSummaryTopK {
		ranked = ranked[:taskSummaryTopK]
	}
	out := make([]*session.Session, 0, len(ranked))
	for _, s := range ranked {
		out = append(out, s.sess)
	}
	return out
}

func recencyTopK(recents []*session.Session, k int) []*session.Session {
	if len(recents) <= k {
		return recents
	}
	return recents[:k]
}

// cosineSimilarity returns the cosine of the angle between two vectors.
func cosineSimilarity(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		fa, fb := float64(a[i]), float64(b[i])
		dot += fa * fb
		na += fa * fa
		nb += fb * fb
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

// taskSummaryEmbedder returns the shared local embedder when its model is
// already on disk, or nil so callers fall back to recency ordering.
func taskSummaryEmbedder() textEmbedder {
	if !embedderModelReady() {
		return nil
	}
	return provider.GlobalLocalEmbedder()
}
