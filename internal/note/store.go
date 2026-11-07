package note

import (
	"database/sql"
	"fmt"
	"log/slog"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/id"
)

type Store struct {
	db *db.DB
}

type Page struct {
	Items    []*Note `json:"items"`
	Total    int     `json:"total"`
	Page     int     `json:"page"`
	PageSize int     `json:"pageSize"`
}

func NewStore(database *db.DB) *Store {
	return &Store{db: database}
}

const noteSelectCols = `id, directory, title, query, content, session_id, status, source, version, embedding, time_created, time_updated`

func (s *Store) Create(note *Note) error {
	src := note.Source
	if src == "" {
		src = SourceAI
	}
	_, err := s.db.Exec(
		`INSERT INTO note (id, directory, title, query, content, session_id, status, source, version, embedding, time_created, time_updated)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		note.ID, note.Directory, note.Title, note.Query, note.Content, note.SessionID, note.Status, src, note.Version, note.Embedding, note.CreatedAt, note.UpdatedAt,
	)
	if err != nil {
		return err
	}
	note.Source = src
	return nil
}

func (s *Store) Get(id string) (*Note, error) {
	row := s.db.QueryRow(
		`SELECT `+noteSelectCols+`
		 FROM note WHERE id = ?`, id,
	)
	return scanNote(row)
}

func (s *Store) GetBySessionID(sessionID string) (*Note, error) {
	row := s.db.QueryRow(
		`SELECT `+noteSelectCols+`
		 FROM note WHERE session_id = ?`, sessionID,
	)
	return scanNote(row)
}

func (s *Store) GetByQuery(directory, query string) (*Note, error) {
	row := s.db.QueryRow(
		`SELECT `+noteSelectCols+`
		 FROM note WHERE directory = ? AND query = ?`, directory, query,
	)
	n, err := scanNote(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return n, err
}

func (s *Store) List(directory string) ([]*Note, error) {
	rows, err := s.db.Query(
		`SELECT `+noteSelectCols+`
		 FROM note WHERE directory = ? ORDER BY time_updated DESC`, directory,
	)
	if err != nil {
		return nil, fmt.Errorf("list notes: %w", err)
	}
	defer rows.Close()

	var notes []*Note
	for rows.Next() {
		n, err := scanNoteRow(rows)
		if err != nil {
			return nil, err
		}
		notes = append(notes, n)
	}
	return notes, nil
}

// ListBySource returns notes filtered by source under the given directory.
func (s *Store) ListBySource(directory, source string) ([]*Note, error) {
	rows, err := s.db.Query(
		`SELECT `+noteSelectCols+`
		 FROM note WHERE directory = ? AND source = ? ORDER BY time_updated DESC`, directory, source,
	)
	if err != nil {
		return nil, fmt.Errorf("list notes by source: %w", err)
	}
	defer rows.Close()

	var notes []*Note
	for rows.Next() {
		n, err := scanNoteRow(rows)
		if err != nil {
			return nil, err
		}
		notes = append(notes, n)
	}
	return notes, nil
}

// ListRecentBySource returns at most n notes of the given source, ordered by
// time_updated DESC. Used to load recent session summaries for L1 context injection.
func (s *Store) ListRecentBySource(directory, source string, n int) ([]*Note, error) {
	if n <= 0 {
		n = 3
	}
	rows, err := s.db.Query(
		`SELECT `+noteSelectCols+`
		 FROM note WHERE directory = ? AND source = ? ORDER BY time_updated DESC LIMIT ?`,
		directory, source, n,
	)
	if err != nil {
		return nil, fmt.Errorf("list recent by source: %w", err)
	}
	defer rows.Close()

	var notes []*Note
	for rows.Next() {
		nt, err := scanNoteRow(rows)
		if err != nil {
			return nil, err
		}
		notes = append(notes, nt)
	}
	return notes, nil
}

func (s *Store) ListPage(directory, query string, page, pageSize int) (*Page, error) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}

	where := `directory = ?`
	args := []any{directory}
	query = strings.TrimSpace(query)
	if query != "" {
		where += ` AND (LOWER(title) LIKE ? OR LOWER(query) LIKE ?)`
		pattern := "%" + strings.ToLower(query) + "%"
		args = append(args, pattern, pattern)
	}

	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM note WHERE `+where, args...).Scan(&total); err != nil {
		return nil, fmt.Errorf("count notes: %w", err)
	}

	offset := (page - 1) * pageSize
	listArgs := append([]any{}, args...)
	listArgs = append(listArgs, pageSize, offset)
	rows, err := s.db.Query(
		`SELECT `+noteSelectCols+`
		 FROM note WHERE `+where+` ORDER BY time_updated DESC LIMIT ? OFFSET ?`,
		listArgs...,
	)
	if err != nil {
		return nil, fmt.Errorf("list note page: %w", err)
	}
	defer rows.Close()

	var notes []*Note
	for rows.Next() {
		n, err := scanNoteRow(rows)
		if err != nil {
			return nil, err
		}
		notes = append(notes, n)
	}
	if notes == nil {
		notes = []*Note{}
	}
	return &Page{
		Items:    notes,
		Total:    total,
		Page:     page,
		PageSize: pageSize,
	}, rows.Err()
}

func (s *Store) UpdateContent(id, title, content, status string, version int) error {
	now := Now()
	_, err := s.db.Exec(
		`UPDATE note SET title = ?, content = ?, status = ?, version = ?, time_updated = ? WHERE id = ?`,
		title, content, status, version, now, id,
	)
	return err
}

// SaveEmbedding stores the vector embedding for a note.
func (s *Store) SaveEmbedding(noteID string, embedding []byte) error {
	now := Now()
	_, err := s.db.Exec(
		`UPDATE note SET embedding = ?, time_updated = ? WHERE id = ?`,
		embedding, now, noteID,
	)
	return err
}

// ListForSemantic returns notes that have embedding vectors under the given directory.
func (s *Store) ListForSemantic(directory string) ([]*Note, error) {
	rows, err := s.db.Query(
		`SELECT `+noteSelectCols+`
		 FROM note WHERE directory = ? AND embedding IS NOT NULL AND length(embedding) > 0 AND status = ?
		 ORDER BY time_updated DESC`, directory, StatusDone,
	)
	if err != nil {
		return nil, fmt.Errorf("list semantic notes: %w", err)
	}
	defer rows.Close()

	var notes []*Note
	for rows.Next() {
		n, err := scanNoteRow(rows)
		if err != nil {
			return nil, err
		}
		notes = append(notes, n)
	}
	return notes, rows.Err()
}

// NoteSearchHit is a single result from combined semantic + FTS note search.
type NoteSearchHit struct {
	ID      string  `json:"id"`
	Title   string  `json:"title"`
	Content string  `json:"content"`
	Score   float64 `json:"score"`
}

// FinalizeBySession is called when the note agent loop completes. It increments
// the version, saves the new content to the note table, and records a version
// entry so the full history is preserved.
func (s *Store) FinalizeBySession(sessionID, content, exitReason string) error {
	note, err := s.GetBySessionID(sessionID)
	if err != nil || note == nil {
		return err
	}
	status := StatusDone
	if exitReason == "error" {
		status = StatusError
	}
	title := extractTitle(content, note.Query)
	nextVersion := note.Version + 1

	if err := s.UpdateContent(note.ID, title, content, status, nextVersion); err != nil {
		return err
	}

	// Record version snapshot
	v := &NoteVersion{
		ID:        id.NewNoteVersionID(),
		NoteID:    note.ID,
		Version:   nextVersion,
		Content:   content,
		CreatedAt: Now(),
	}
	return s.createVersion(v)
}

func (s *Store) createVersion(v *NoteVersion) error {
	_, err := s.db.Exec(
		`INSERT INTO note_version (id, note_id, version, content, created_at) VALUES (?, ?, ?, ?, ?)`,
		v.ID, v.NoteID, v.Version, v.Content, v.CreatedAt,
	)
	return err
}

func (s *Store) ListVersions(noteID string) ([]*NoteVersion, error) {
	rows, err := s.db.Query(
		`SELECT id, note_id, version, content, created_at FROM note_version WHERE note_id = ? ORDER BY version DESC`,
		noteID,
	)
	if err != nil {
		return nil, fmt.Errorf("list note versions: %w", err)
	}
	defer rows.Close()

	var versions []*NoteVersion
	for rows.Next() {
		var v NoteVersion
		if err := rows.Scan(&v.ID, &v.NoteID, &v.Version, &v.Content, &v.CreatedAt); err != nil {
			return nil, err
		}
		versions = append(versions, &v)
	}
	return versions, nil
}

// SaveContent updates a note's title and content, increments version, and records a version snapshot.
func (s *Store) SaveContent(noteID, title, content string) error {
	n, err := s.Get(noteID)
	if err != nil || n == nil {
		return fmt.Errorf("note not found: %w", err)
	}
	nextVersion := n.Version + 1
	if err := s.UpdateContent(noteID, title, content, StatusDone, nextVersion); err != nil {
		return err
	}
	v := &NoteVersion{
		ID:        id.NewNoteVersionID(),
		NoteID:    noteID,
		Version:   nextVersion,
		Content:   content,
		CreatedAt: Now(),
	}
	return s.createVersion(v)
}

// RecoverStuckNotes finds all notes still in "generating" status and marks
// them as "error". This runs on server startup to handle notes whose agent
// loop was interrupted by a server restart or crash.
func (s *Store) RecoverStuckNotes() ([]*Note, error) {
	rows, err := s.db.Query(
		`SELECT `+noteSelectCols+`
		 FROM note WHERE status = ?`, StatusGenerating,
	)
	if err != nil {
		return nil, fmt.Errorf("recover stuck notes: %w", err)
	}
	defer rows.Close()

	var stuck []*Note
	for rows.Next() {
		n, err := scanNoteRow(rows)
		if err != nil {
			return nil, err
		}
		stuck = append(stuck, n)
	}

	now := Now()
	for _, n := range stuck {
		title := n.Title
		if title == "" || strings.HasPrefix(title, "Note: ") {
			title = n.Query
			if len(title) > 60 {
				title = title[:60] + "…"
			}
		}
		content := n.Content
		if content == "" {
			content = "# " + title + "\n\n> Note generation was interrupted.\n\n**Query:** " + n.Query + "\n"
		}
		_, err := s.db.Exec(
			`UPDATE note SET status = ?, title = ?, content = ?, time_updated = ? WHERE id = ?`,
			StatusError, title, content, now, n.ID,
		)
		if err != nil {
			slog.Warn("recover stuck note: failed to update", "note", n.ID, "err", err)
			continue
		}
		n.Status = StatusError
		n.Title = title
		n.Content = content
		n.UpdatedAt = now
	}

	return stuck, nil
}

func (s *Store) Delete(id string) error {
	_, err := s.db.Exec(`DELETE FROM note WHERE id = ?`, id)
	return err
}

// DeleteBySessionSource deletes all notes matching the given session ID and source.
// Used to clean up temporary progress notes after a task completes or fails.
func (s *Store) DeleteBySessionSource(sessionID, source string) error {
	if sessionID == "" || source == "" {
		return nil
	}
	_, err := s.db.Exec(
		`DELETE FROM note WHERE session_id = ? AND source = ?`,
		sessionID, source,
	)
	return err
}

// SearchLiteItem is a lightweight search result containing only ID and topic (title).
type SearchLiteItem struct {
	ID    string `json:"id"`
	Topic string `json:"topic"`
}

// SearchLite performs full-text search on note title/content/query using FTS5.
// keyword is optional (if empty, returns all notes matching category).
// category is optional — when provided, filters by the note title prefix
// (e.g. "architecture" matches titles starting with "架构 ·").
// max limits the number of results (default 20, max 100).
func (s *Store) SearchLite(keyword, category string, max int) ([]*SearchLiteItem, error) {
	if max <= 0 {
		max = 20
	}
	if max > 100 {
		max = 100
	}

	if keyword != "" {
		keyword = strings.TrimSpace(keyword)
	}

	// Map category short names to title prefix labels for filtering
	titlePrefix := ""
	if category != "" {
		switch category {
		case "architecture":
			titlePrefix = "架构"
		case "flow":
			titlePrefix = "流程"
		case "convention":
			titlePrefix = "约定"
		default:
			titlePrefix = category
		}
	}

	var items []*SearchLiteItem
	if keyword != "" {
		// FTS5 search: match keyword against title, content, query
		query := `SELECT n.id, n.title FROM note n
			INNER JOIN note_fts f ON f.note_id = n.id
			WHERE note_fts MATCH ?`
		args := []any{keyword}
		if titlePrefix != "" {
			query += ` AND n.title LIKE ?`
			args = append(args, titlePrefix+"%")
		}
		query += ` ORDER BY n.time_updated DESC LIMIT ?`
		args = append(args, max)

		rows, err := s.db.Query(query, args...)
		if err != nil {
			return nil, fmt.Errorf("fts search notes: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var item SearchLiteItem
			if err := rows.Scan(&item.ID, &item.Topic); err != nil {
				return nil, err
			}
			items = append(items, &item)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	} else {
		// No keyword: just list by category title prefix
		query := `SELECT id, title FROM note`
		var args []any
		if titlePrefix != "" {
			query += ` WHERE title LIKE ?`
			args = append(args, titlePrefix+"%")
		}
		query += ` ORDER BY time_updated DESC LIMIT ?`
		args = append(args, max)

		rows, err := s.db.Query(query, args...)
		if err != nil {
			return nil, fmt.Errorf("list notes: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var item SearchLiteItem
			if err := rows.Scan(&item.ID, &item.Topic); err != nil {
				return nil, err
			}
			items = append(items, &item)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}

	if items == nil {
		items = []*SearchLiteItem{}
	}
	return items, nil
}

// SearchContent performs FTS5 search and returns full note data (including content)
// suitable for doc_retrieve hybrid results.
func (s *Store) SearchContent(directory, keyword string, max int) ([]*NoteSearchHit, error) {
	if max <= 0 {
		max = 10
	}
	if max > 50 {
		max = 50
	}
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, nil
	}

	rows, err := s.db.Query(
		`SELECT n.id, n.title, n.content FROM note n
		 INNER JOIN note_fts f ON f.note_id = n.id
		 WHERE note_fts MATCH ? AND n.directory = ? AND n.status = ?
		 ORDER BY n.time_updated DESC LIMIT ?`,
		keyword, directory, StatusDone, max,
	)
	if err != nil {
		return nil, fmt.Errorf("fts search content: %w", err)
	}
	defer rows.Close()

	var hits []*NoteSearchHit
	for rows.Next() {
		var h NoteSearchHit
		if err := rows.Scan(&h.ID, &h.Title, &h.Content); err != nil {
			return nil, err
		}
		hits = append(hits, &h)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if hits == nil {
		hits = []*NoteSearchHit{}
	}
	return hits, nil
}

// DeleteIndexNotes removes notes generated by document indexing for a workspace.
func (s *Store) DeleteIndexNotes(directory string) (int, error) {
	notes, err := s.List(directory)
	if err != nil {
		return 0, err
	}
	deleted := 0
	for _, n := range notes {
		if n.Source != SourceIndex && !strings.HasPrefix(n.Query, "doc-index:") {
			continue
		}
		if err := s.Delete(n.ID); err != nil {
			return deleted, err
		}
		deleted++
	}
	return deleted, nil
}

func scanNote(row *sql.Row) (*Note, error) {
	var n Note
	var sessionID sql.NullString
	err := row.Scan(&n.ID, &n.Directory, &n.Title, &n.Query, &n.Content, &sessionID, &n.Status, &n.Source, &n.Version, &n.Embedding, &n.CreatedAt, &n.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get note: %w", err)
	}
	n.SessionID = sessionID.String
	if n.Source == "" {
		n.Source = SourceAI
	}
	return &n, nil
}

func scanNoteRow(rows *sql.Rows) (*Note, error) {
	var n Note
	var sessionID sql.NullString
	err := rows.Scan(&n.ID, &n.Directory, &n.Title, &n.Query, &n.Content, &sessionID, &n.Status, &n.Source, &n.Version, &n.Embedding, &n.CreatedAt, &n.UpdatedAt)
	if err != nil {
		return nil, err
	}
	n.SessionID = sessionID.String
	if n.Source == "" {
		n.Source = SourceAI
	}
	return &n, nil
}

func extractTitle(content, query string) string {
	for _, line := range strings.SplitN(content, "\n", 20) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "# ") {
			return strings.TrimPrefix(line, "# ")
		}
	}
	if len(query) > 60 {
		return query[:60] + "…"
	}
	return query
}
