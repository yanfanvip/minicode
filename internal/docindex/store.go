package docindex

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/id"
)

const pageSelectCols = `id, doc_path, page_num, section_title, heading_level, keywords, labels, summary, content_hash, indexed_at`

// likeEscape is the escape character declared by every prefix LIKE in this package.
const likeEscape = `\`

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// likePrefix turns a directory path into a LIKE pattern that matches it literally.
// Paths routinely contain "_" (and on Windows "\"), both of which LIKE would
// otherwise treat as syntax, so every prefix query pairs this with ESCAPE '\'.
func likePrefix(dirPrefix string) string {
	return likeEscaper.Replace(dirPrefix) + "%"
}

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
		entry.ID = id.NewNoteID()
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
		`INSERT INTO doc_page_index (id, doc_path, page_num, section_title, heading_level, keywords, labels, summary, content_hash, embedding, indexed_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(doc_path, page_num) DO UPDATE SET
		   section_title = CASE WHEN excluded.section_title != '' THEN excluded.section_title ELSE doc_page_index.section_title END,
		   heading_level = CASE WHEN excluded.heading_level > 0 THEN excluded.heading_level ELSE doc_page_index.heading_level END,
		   keywords = excluded.keywords,
		   labels = excluded.labels,
		   summary = CASE WHEN excluded.summary != '' THEN excluded.summary ELSE doc_page_index.summary END,
		   content_hash = CASE WHEN excluded.content_hash != '' THEN excluded.content_hash ELSE doc_page_index.content_hash END,
		   embedding = CASE WHEN excluded.embedding IS NOT NULL AND length(excluded.embedding) > 0 THEN excluded.embedding ELSE doc_page_index.embedding END,
		   indexed_at = excluded.indexed_at`,
		entry.ID, entry.DocPath, entry.PageNum, entry.SectionTitle, entry.HeadingLevel,
		string(keywordsJSON), string(labelsJSON), entry.Summary, entry.ContentHash, entry.Embedding, entry.IndexedAt,
	)
	return err
}

// EnsureSectionMeta registers section metadata before labels are generated.
// contentHash records the source file state this row was extracted from; an
// empty value leaves any previously stored hash untouched. sourceMtime/
// sourceSize record the file's mtime (unix millis) and byte size at the time
// contentHash was computed, so a later run can skip re-hashing a file whose
// mtime and size haven't changed (see DocFileState and the indexer's
// staleness pre-filter); a non-positive value leaves the stored one alone.
func (s *Store) EnsureSectionMeta(docPath string, pageNum int, sectionTitle string, headingLevel int, contentHash string, sourceMtime, sourceSize int64) error {
	now := time.Now().UnixMilli()
	_, err := s.db.Exec(
		`INSERT INTO doc_page_index (id, doc_path, page_num, section_title, heading_level, keywords, labels, summary, content_hash, source_mtime, source_size, indexed_at)
		 VALUES (?, ?, ?, ?, ?, '[]', '[]', '', ?, ?, ?, ?)
		 ON CONFLICT(doc_path, page_num) DO UPDATE SET
		   section_title = CASE WHEN excluded.section_title != '' THEN excluded.section_title ELSE doc_page_index.section_title END,
		   heading_level = CASE WHEN excluded.heading_level > 0 THEN excluded.heading_level ELSE doc_page_index.heading_level END,
		   content_hash = CASE WHEN excluded.content_hash != '' THEN excluded.content_hash ELSE doc_page_index.content_hash END,
		   source_mtime = CASE WHEN excluded.source_mtime > 0 THEN excluded.source_mtime ELSE doc_page_index.source_mtime END,
		   source_size = CASE WHEN excluded.source_size > 0 THEN excluded.source_size ELSE doc_page_index.source_size END`,
		id.NewNoteID(), docPath, pageNum, sectionTitle, headingLevel, contentHash, sourceMtime, sourceSize, now,
	)
	return err
}

// DocContentHash returns the source hash recorded for an indexed document.
// It reports ok=false when the document has no rows yet.
func (s *Store) DocContentHash(docPath string) (string, bool, error) {
	var hash string
	err := s.db.QueryRow(
		`SELECT content_hash FROM doc_page_index WHERE doc_path = ? ORDER BY page_num ASC LIMIT 1`,
		docPath,
	).Scan(&hash)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read doc content hash: %w", err)
	}
	return hash, true, nil
}

// DocFileState returns the content hash and recorded source mtime/size for an
// indexed document, used by the indexer's staleness pre-filter to decide
// whether a file needs re-hashing at all. It reports indexed=false when the
// document has no rows yet.
func (s *Store) DocFileState(docPath string) (hash string, mtime int64, size int64, indexed bool, err error) {
	err = s.db.QueryRow(
		`SELECT content_hash, source_mtime, source_size FROM doc_page_index WHERE doc_path = ? ORDER BY page_num ASC LIMIT 1`,
		docPath,
	).Scan(&hash, &mtime, &size)
	if err == sql.ErrNoRows {
		return "", 0, 0, false, nil
	}
	if err != nil {
		return "", 0, 0, false, fmt.Errorf("read doc file state: %w", err)
	}
	return hash, mtime, size, true, nil
}

// ListIndexedDocPaths returns the distinct document paths indexed under dirPrefix.
func (s *Store) ListIndexedDocPaths(dirPrefix string) ([]string, error) {
	rows, err := s.db.Query(
		`SELECT DISTINCT doc_path FROM doc_page_index
		 WHERE doc_path LIKE ? ESCAPE '`+likeEscape+`'
		 ORDER BY doc_path ASC`,
		likePrefix(dirPrefix),
	)
	if err != nil {
		return nil, fmt.Errorf("list indexed doc paths: %w", err)
	}
	defer rows.Close()

	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, fmt.Errorf("scan indexed doc path: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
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
	qvec, err := embedQuery(ctx, embedder, query)
	if err != nil {
		return nil, err
	}
	return s.semanticSearchWithVector(ctx, dirPrefix, qvec, topK)
}

// SemanticSearchWithVector finds indexed pages using an already computed query
// vector, avoiding a duplicate embedding call.
func (s *Store) SemanticSearchWithVector(ctx context.Context, dirPrefix string, qvec []float32, topK int) ([]SearchResult, error) {
	if len(qvec) == 0 {
		return nil, fmt.Errorf("empty query embedding")
	}
	return s.semanticSearchWithVector(ctx, dirPrefix, qvec, topK)
}

func embedQuery(ctx context.Context, embedder Embedder, query string) ([]float32, error) {
	vecs, err := embedder.Embed(ctx, []string{query})
	if err != nil {
		return nil, fmt.Errorf("embed query: %w", err)
	}
	if len(vecs) == 0 || len(vecs[0]) == 0 {
		return nil, fmt.Errorf("empty query embedding")
	}
	return vecs[0], nil
}

func (s *Store) semanticSearchWithVector(ctx context.Context, dirPrefix string, qvec []float32, topK int) ([]SearchResult, error) {
	if topK <= 0 {
		topK = 8
	}

	rows, err := s.db.Query(
		`SELECT id, doc_path, page_num, section_title, heading_level, keywords, labels, summary, content_hash, indexed_at, embedding
		 FROM doc_page_index
		 WHERE doc_path LIKE ? ESCAPE '`+likeEscape+`' AND embedding IS NOT NULL AND length(embedding) > 0
		 ORDER BY doc_path ASC, page_num ASC`,
		likePrefix(dirPrefix),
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
		dvec := BytesToFloats(entry.Embedding)
		if dvec == nil || len(dvec) != len(qvec) {
			continue
		}
		score := cosine(qvec, dvec)
		if score < 0 {
			score = 0
		}
		hits = append(hits, SearchResult{
			DocPath:      entry.DocPath,
			PageNum:      entry.PageNum,
			SectionTitle: entry.SectionTitle,
			Labels:       entry.Labels,
			Summary:      entry.Summary,
			Score:        score,
			IndexedAt:    entry.IndexedAt,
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
		`SELECT `+pageSelectCols+`
		 FROM doc_page_index
		 WHERE doc_path LIKE ? ESCAPE '`+likeEscape+`'
		   AND (embedding IS NULL OR length(embedding) = 0)
		   AND labels != '[]'
		 ORDER BY doc_path ASC, page_num ASC`,
		likePrefix(dirPrefix),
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
		`SELECT `+pageSelectCols+` FROM doc_page_index WHERE doc_path = ? ORDER BY page_num ASC`, docPath,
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

// ListDocFiles returns indexed document entries whose doc_path starts with dirPrefix.
func (s *Store) ListDocFiles(dirPrefix string) ([]*PageEntry, error) {
	rows, err := s.db.Query(
		`SELECT `+pageSelectCols+`
		 FROM doc_page_index
		 WHERE doc_path LIKE ? ESCAPE '`+likeEscape+`'
		 ORDER BY doc_path ASC, page_num ASC`,
		likePrefix(dirPrefix),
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
	_, err := s.db.Exec(
		`DELETE FROM doc_page_index WHERE doc_path LIKE ? ESCAPE '`+likeEscape+`'`,
		likePrefix(dirPrefix),
	)
	return err
}

func scanEntryBasic(rows *sql.Rows) (*PageEntry, error) {
	var e PageEntry
	var keywordsJSON, labelsJSON string
	if err := rows.Scan(&e.ID, &e.DocPath, &e.PageNum, &e.SectionTitle, &e.HeadingLevel, &keywordsJSON, &labelsJSON, &e.Summary, &e.ContentHash, &e.IndexedAt); err != nil {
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
	if err := rows.Scan(&e.ID, &e.DocPath, &e.PageNum, &e.SectionTitle, &e.HeadingLevel, &keywordsJSON, &labelsJSON, &e.Summary, &e.ContentHash, &e.IndexedAt, &e.Embedding); err != nil {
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

// FTSSearch performs full-text search on doc_page_index via the FTS5 index.
// It returns SearchResults for pages whose section_title/summary/labels match the query.
func (s *Store) FTSSearch(dirPrefix, query string, topK int) ([]SearchResult, error) {
	if topK <= 0 {
		topK = 8
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}

	rows, err := s.db.Query(
		`SELECT p.id, p.doc_path, p.page_num, p.section_title, p.heading_level, p.keywords, p.labels, p.summary, p.content_hash, p.indexed_at
		 FROM doc_page_index p
		 INNER JOIN doc_page_fts f ON f.page_id = p.id
		 WHERE doc_page_fts MATCH ? AND p.doc_path LIKE ? ESCAPE '`+likeEscape+`'
		 ORDER BY p.doc_path ASC, p.page_num ASC
		 LIMIT ?`,
		query, likePrefix(dirPrefix), topK,
	)
	if err != nil {
		return nil, fmt.Errorf("fts search docs: %w", err)
	}
	defer rows.Close()

	var hits []SearchResult
	for rows.Next() {
		var e PageEntry
		var keywordsJSON, labelsJSON string
		if err := rows.Scan(&e.ID, &e.DocPath, &e.PageNum, &e.SectionTitle, &e.HeadingLevel, &keywordsJSON, &labelsJSON, &e.Summary, &e.ContentHash, &e.IndexedAt); err != nil {
			continue
		}
		_ = json.Unmarshal([]byte(keywordsJSON), &e.Keywords)
		_ = json.Unmarshal([]byte(labelsJSON), &e.Labels)
		hits = append(hits, SearchResult{
			DocPath:      e.DocPath,
			PageNum:      e.PageNum,
			SectionTitle: e.SectionTitle,
			Labels:       e.Labels,
			Summary:      e.Summary,
			Score:        1.0, // FTS exact match gets base score
			IndexedAt:    e.IndexedAt,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if hits == nil {
		hits = []SearchResult{}
	}
	return hits, nil
}

// RRFMerge combines FTS and vector search results using Reciprocal Rank Fusion.
// k controls the RRF constant (higher = less top-heavy). Returns the topK highest-scored results.
func RRFMerge(ftsHits, vecHits []SearchResult, topK int) []SearchResult {
	if topK <= 0 {
		topK = 10
	}
	const rrfK = 60.0 // standard RRF constant

	type scored struct {
		hit   SearchResult
		score float64
	}
	merged := make(map[string]*scored)

	// Add FTS hits with rank-based score.
	for rank, hit := range ftsHits {
		key := fmt.Sprintf("%s:%d", hit.DocPath, hit.PageNum)
		if existing, ok := merged[key]; ok {
			existing.score += 1.0 / (rrfK + float64(rank+1))
		} else {
			merged[key] = &scored{hit: hit, score: 1.0 / (rrfK + float64(rank+1))}
		}
	}

	// Add vector hits with rank-based score.
	for rank, hit := range vecHits {
		key := fmt.Sprintf("%s:%d", hit.DocPath, hit.PageNum)
		if existing, ok := merged[key]; ok {
			existing.score += 1.0 / (rrfK + float64(rank+1))
		} else {
			merged[key] = &scored{hit: hit, score: 1.0 / (rrfK + float64(rank+1))}
		}
	}

	// Sort by RRF score descending.
	result := make([]SearchResult, 0, len(merged))
	for _, m := range merged {
		h := m.hit
		h.Score = m.score
		result = append(result, h)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Score > result[j].Score })
	if len(result) > topK {
		result = result[:topK]
	}
	return result
}
