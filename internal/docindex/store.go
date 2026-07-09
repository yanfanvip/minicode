package docindex

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/id"
)

// Store provides persistence for doc_page_index entries.
type Store struct {
	db *db.DB
}

// NewStore creates a new Store backed by the given database.
func NewStore(database *db.DB) *Store {
	return &Store{db: database}
}

// Upsert inserts or replaces a PageEntry in the database.
func (s *Store) Upsert(entry *PageEntry) error {
	if entry.ID == "" {
		entry.ID = id.NewNoteID() // reuse the ULID generator for a unique ID
	}
	if entry.IndexedAt == 0 {
		entry.IndexedAt = time.Now().UnixMilli()
	}
	if entry.Keywords == nil {
		entry.Keywords = []string{}
	}
	if entry.Labels == nil {
		entry.Labels = []string{}
	}
	keywordsJSON, err := json.Marshal(entry.Keywords)
	if err != nil {
		return fmt.Errorf("marshal keywords: %w", err)
	}
	labelsJSON, err := json.Marshal(entry.Labels)
	if err != nil {
		return fmt.Errorf("marshal labels: %w", err)
	}
	_, err = s.db.Exec(
		`INSERT INTO doc_page_index (id, doc_path, page_num, keywords, labels, summary, embedding, indexed_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(doc_path, page_num) DO UPDATE SET
		   keywords = excluded.keywords,
		   labels = excluded.labels,
		   summary = CASE WHEN excluded.summary != '' THEN excluded.summary ELSE doc_page_index.summary END,
		   embedding = CASE WHEN excluded.embedding IS NOT NULL AND length(excluded.embedding) > 0 THEN excluded.embedding ELSE doc_page_index.embedding END,
		   indexed_at = excluded.indexed_at`,
		entry.ID, entry.DocPath, entry.PageNum,
		string(keywordsJSON), string(labelsJSON), entry.Summary, entry.Embedding, entry.IndexedAt,
	)
	return err
}

// UpdateEmbedding stores the vector and summary for a page.
func (s *Store) UpdateEmbedding(docPath string, pageNum int, embedding []byte, summary string) error {
	_, err := s.db.Exec(
		`UPDATE doc_page_index SET embedding = ?, summary = ? WHERE doc_path = ? AND page_num = ?`,
		embedding, summary, docPath, pageNum,
	)
	return err
}

// SemanticSearch finds the most similar indexed pages under dirPrefix.
func (s *Store) SemanticSearch(ctx context.Context, embedder Embedder, dirPrefix, query string, topK int) ([]SearchResult, error) {
	if embedder == nil {
		return nil, fmt.Errorf("embedder unavailable")
	}
	if topK <= 0 {
		topK = 8
	}
	vecs, err := embedder.Embed(ctx, []string{query})
	if err != nil {
		return nil, fmt.Errorf("embed query: %w", err)
	}
	if len(vecs) == 0 || len(vecs[0]) == 0 {
		return nil, fmt.Errorf("empty query embedding")
	}
	qvec := vecs[0]

	rows, err := s.db.Query(
		`SELECT id, doc_path, page_num, keywords, labels, summary, embedding, indexed_at
		 FROM doc_page_index
		 WHERE doc_path LIKE ? AND embedding IS NOT NULL AND length(embedding) > 0
		 ORDER BY doc_path ASC`,
		dirPrefix+"%",
	)
	if err != nil {
		return nil, fmt.Errorf("list embeddings: %w", err)
	}
	defer rows.Close()

	var hits []SearchResult
	for rows.Next() {
		entry, err := scanEntryWithEmbedding(rows)
		if err != nil {
			continue
		}
		dvec := bytesToFloats(entry.Embedding)
		if dvec == nil || len(dvec) != len(qvec) {
			continue
		}
		score := cosine(qvec, dvec)
		if score < 0 {
			score = 0
		}
		hits = append(hits, SearchResult{
			DocPath:   entry.DocPath,
			PageNum:   entry.PageNum,
			Labels:    entry.Labels,
			Summary:   entry.Summary,
			Score:     score,
			IndexedAt: entry.IndexedAt,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	sort.Slice(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
	if len(hits) > topK {
		hits = hits[:topK]
	}
	return hits, nil
}

// ListPendingEmbeddings returns pages that have labels but no embedding vector.
func (s *Store) ListPendingEmbeddings(dirPrefix string) ([]*PageEntry, error) {
	rows, err := s.db.Query(
		`SELECT id, doc_path, page_num, keywords, labels, summary, indexed_at
		 FROM doc_page_index
		 WHERE doc_path LIKE ?
		   AND (embedding IS NULL OR length(embedding) = 0)
		   AND labels != '[]'
		 ORDER BY doc_path ASC`,
		dirPrefix+"%",
	)
	if err != nil {
		return nil, fmt.Errorf("list pending embeddings: %w", err)
	}
	defer rows.Close()

	var entries []*PageEntry
	for rows.Next() {
		entry, err := scanEntryBasic(rows)
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}

// GetByDoc returns all PageEntry rows for a given document path.
func (s *Store) GetByDoc(docPath string) ([]*PageEntry, error) {
	rows, err := s.db.Query(
		`SELECT id, doc_path, page_num, keywords, labels, summary, indexed_at
		 FROM doc_page_index WHERE doc_path = ? ORDER BY page_num ASC`, docPath,
	)
	if err != nil {
		return nil, fmt.Errorf("get by doc: %w", err)
	}
	defer rows.Close()

	var entries []*PageEntry
	for rows.Next() {
		e, err := scanEntryBasic(rows)
		if err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

// DeleteByDoc removes all PageEntry rows for a given document path.
func (s *Store) DeleteByDoc(docPath string) error {
	_, err := s.db.Exec(`DELETE FROM doc_page_index WHERE doc_path = ?`, docPath)
	return err
}

// UpdateLabels updates only the labels field for a specific page.
func (s *Store) UpdateLabels(docPath string, pageNum int, labels []string) error {
	if labels == nil {
		labels = []string{}
	}
	labelsJSON, err := json.Marshal(labels)
	if err != nil {
		return fmt.Errorf("marshal labels: %w", err)
	}
	_, err = s.db.Exec(
		`UPDATE doc_page_index SET labels = ? WHERE doc_path = ? AND page_num = ?`,
		string(labelsJSON), docPath, pageNum,
	)
	return err
}

// ListDocsSummary returns one DocSummary per unique doc_path whose path starts
// with dirPrefix. It aggregates in a single query and does not load per-page
// label data — callers that need full pages should use GetByDoc.
func (s *Store) ListDocsSummary(dirPrefix string) ([]*DocSummary, error) {
	rows, err := s.db.Query(
		`SELECT doc_path, COUNT(*) AS page_count, MAX(indexed_at) AS indexed_at
		 FROM doc_page_index WHERE doc_path LIKE ?
		 GROUP BY doc_path ORDER BY doc_path`,
		dirPrefix+"%",
	)
	if err != nil {
		return nil, fmt.Errorf("list docs summary: %w", err)
	}
	defer rows.Close()

	var summaries []*DocSummary
	for rows.Next() {
		var sum DocSummary
		if err := rows.Scan(&sum.DocPath, &sum.PageCount, &sum.IndexedAt); err != nil {
			return nil, fmt.Errorf("scan doc summary: %w", err)
		}
		summaries = append(summaries, &sum)
	}
	return summaries, rows.Err()
}

// ListTextFiles returns indexed text/code entries whose doc_path starts with dirPrefix,
// ordered by path. Each text/code file has exactly one entry (page 1).
func (s *Store) ListTextFiles(dirPrefix string) ([]*PageEntry, error) {
	rows, err := s.db.Query(
		`SELECT id, doc_path, page_num, keywords, labels, summary, indexed_at
		 FROM doc_page_index
		 WHERE doc_path LIKE ? AND LOWER(doc_path) NOT LIKE '%.pdf'
		 ORDER BY doc_path ASC`,
		dirPrefix+"%",
	)
	if err != nil {
		return nil, fmt.Errorf("list text files: %w", err)
	}
	defer rows.Close()

	var entries []*PageEntry
	for rows.Next() {
		e, err := scanEntryBasic(rows)
		if err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

// IsDocIndexed reports whether any pages for the given document path exist in the index.
func (s *Store) IsDocIndexed(docPath string) (bool, error) {
	var count int
	err := s.db.QueryRow(
		`SELECT COUNT(*) FROM doc_page_index WHERE doc_path = ?`, docPath,
	).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("check doc indexed: %w", err)
	}
	return count > 0, nil
}

// DeleteAllByPrefix deletes all entries for docs whose path starts with dirPrefix.
func (s *Store) DeleteAllByPrefix(dirPrefix string) error {
	_, err := s.db.Exec(`DELETE FROM doc_page_index WHERE doc_path LIKE ?`, dirPrefix+"%")
	return err
}

func scanEntryBasic(rows *sql.Rows) (*PageEntry, error) {
	var e PageEntry
	var keywordsJSON, labelsJSON string
	if err := rows.Scan(&e.ID, &e.DocPath, &e.PageNum, &keywordsJSON, &labelsJSON, &e.Summary, &e.IndexedAt); err != nil {
		return nil, fmt.Errorf("scan entry: %w", err)
	}
	if err := json.Unmarshal([]byte(keywordsJSON), &e.Keywords); err != nil {
		e.Keywords = []string{}
	}
	if err := json.Unmarshal([]byte(labelsJSON), &e.Labels); err != nil {
		e.Labels = []string{}
	}
	return &e, nil
}

func scanEntryWithEmbedding(rows *sql.Rows) (*PageEntry, error) {
	var e PageEntry
	var keywordsJSON, labelsJSON string
	if err := rows.Scan(&e.ID, &e.DocPath, &e.PageNum, &keywordsJSON, &labelsJSON, &e.Summary, &e.Embedding, &e.IndexedAt); err != nil {
		return nil, fmt.Errorf("scan entry: %w", err)
	}
	if err := json.Unmarshal([]byte(keywordsJSON), &e.Keywords); err != nil {
		e.Keywords = []string{}
	}
	if err := json.Unmarshal([]byte(labelsJSON), &e.Labels); err != nil {
		e.Labels = []string{}
	}
	return &e, nil
}
