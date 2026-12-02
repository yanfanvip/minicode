package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/session"
)

// fakeTextEmbedder maps documents to hand-crafted vectors by keyword so tests
// can control semantic similarity deterministically.
type fakeTextEmbedder struct {
	err error
}

func (f *fakeTextEmbedder) Embed(ctx context.Context, inputs []string) ([][]float32, error) {
	if f.err != nil {
		return nil, f.err
	}
	out := make([][]float32, len(inputs))
	for i, in := range inputs {
		switch {
		case strings.Contains(in, "bug") || strings.Contains(in, "修复"):
			out[i] = []float32{1, 0, 0}
		case strings.Contains(in, "文档") || strings.Contains(in, "docs"):
			out[i] = []float32{0, 1, 0}
		default:
			out[i] = []float32{0, 0, 1}
		}
	}
	return out, nil
}

func taskSession(id, title, summary string) *session.Session {
	return &session.Session{ID: session.SessionID(id), Title: title, TaskSummary: summary}
}

func TestCosineSimilarity(t *testing.T) {
	if s := cosineSimilarity([]float32{1, 0}, []float32{1, 0}); s < 0.99 {
		t.Fatalf("identical vectors must score ~1, got %f", s)
	}
	if s := cosineSimilarity([]float32{1, 0}, []float32{0, 1}); s > 0.01 {
		t.Fatalf("orthogonal vectors must score ~0, got %f", s)
	}
	if s := cosineSimilarity(nil, []float32{1}); s != 0 {
		t.Fatalf("mismatched vectors must score 0, got %f", s)
	}
}

// exactEmbedder returns fixed vectors: query=[1,0], each doc=[0.8,0.6]
// (cosine ≈ 0.8) so a custom threshold above/below 0.8 is observable.
type exactEmbedder struct{}

func (exactEmbedder) Embed(ctx context.Context, inputs []string) ([][]float32, error) {
	out := make([][]float32, len(inputs))
	for i := range inputs {
		if i == 0 {
			out[i] = []float32{1, 0}
		} else {
			out[i] = []float32{0.8, 0.6}
		}
	}
	return out, nil
}

func TestSelectRelevantTaskSummaries_CustomThreshold(t *testing.T) {
	recents := []*session.Session{taskSession("s1", "标题", "内容")}
	// Default floor (0.25) passes cosine≈0.8.
	got := selectRelevantTaskSummaries(context.Background(), exactEmbedder{}, "q", recents, 0)
	if len(got) != 1 {
		t.Fatalf("default threshold must pass 0.8 similarity, got %d", len(got))
	}
	// Custom floor above 0.8 drops everything.
	got = selectRelevantTaskSummaries(context.Background(), exactEmbedder{}, "q", recents, 0.9)
	if len(got) != 0 {
		t.Fatalf("custom threshold 0.9 must drop 0.8 similarity, got %d", len(got))
	}
}

func TestSelectRelevantTaskSummaries_DropsUnrelated(t *testing.T) {
	recents := []*session.Session{
		taskSession("s1", "修登录 bug", "修复了登录流程中的空指针 bug"),
		taskSession("s2", "写使用文档", "为项目撰写了使用文档 docs"),
		taskSession("s3", "重构日志模块", "重写了日志模块的输出格式"),
	}
	got := selectRelevantTaskSummaries(context.Background(), &fakeTextEmbedder{}, "帮我修一个登录 bug", recents, 0)
	if len(got) != 1 {
		t.Fatalf("expected only the related summary, got %d", len(got))
	}
	if got[0].ID != "s1" {
		t.Fatalf("expected s1 (bug fix), got %s", got[0].ID)
	}
}

func TestSelectRelevantTaskSummaries_NothingRelatedInjectsNothing(t *testing.T) {
	recents := []*session.Session{
		taskSession("s1", "写使用文档", "为项目撰写了使用文档 docs"),
		taskSession("s2", "整理笔记", "整理了读书笔记 docs"),
	}
	// Query maps to [1,0]; both docs summaries map to [0,1] — nothing relevant.
	got := selectRelevantTaskSummaries(context.Background(), &fakeTextEmbedder{}, "修一个崩溃 bug", recents, 0)
	if got != nil {
		t.Fatalf("unrelated summaries must be dropped entirely, got %d", len(got))
	}
}

func TestSelectRelevantTaskSummaries_TopKCap(t *testing.T) {
	var recents []*session.Session
	for i := 0; i < 5; i++ {
		recents = append(recents, taskSession("s"+string(rune('0'+i)), "修复 bug", "修复了若干 bug 问题"))
	}
	got := selectRelevantTaskSummaries(context.Background(), &fakeTextEmbedder{}, "修 bug", recents, 0)
	if len(got) != taskSummaryTopK {
		t.Fatalf("expected top %d, got %d", taskSummaryTopK, len(got))
	}
}

func TestSelectRelevantTaskSummaries_NoEmbedderFallsBackToRecency(t *testing.T) {
	recents := []*session.Session{
		taskSession("s1", "t1", "a"),
		taskSession("s2", "t2", "b"),
		taskSession("s3", "t3", "c"),
		taskSession("s4", "t4", "d"),
	}
	got := selectRelevantTaskSummaries(context.Background(), nil, "query", recents, 0)
	if len(got) != taskSummaryTopK {
		t.Fatalf("expected recency top %d, got %d", taskSummaryTopK, len(got))
	}
	if got[0].ID != "s1" || got[2].ID != "s3" {
		t.Fatalf("fallback must keep recency order, got %v", []string{string(got[0].ID), string(got[2].ID)})
	}
}

func TestSelectRelevantTaskSummaries_EmbedErrorFallsBackToRecency(t *testing.T) {
	recents := []*session.Session{
		taskSession("s1", "t1", "a"),
		taskSession("s2", "t2", "b"),
	}
	got := selectRelevantTaskSummaries(context.Background(), &fakeTextEmbedder{err: errors.New("boom")}, "query", recents, 0)
	if len(got) != 2 {
		t.Fatalf("embed failure must fall back to recency order, got %d", len(got))
	}
}
