package semindex

import (
	"path/filepath"
	"time"
)

// Per-file index bookkeeping.
//
// The table answers one question the fact tables cannot: which version of this file
// is in the index. symbol_index.updated_at is close but wrong for the three cases
// that matter — a file that produces no symbols has no row, a file deleted from disk
// leaves nothing to compare against, and "when we wrote the index" cannot be
// compared with an mtime without a race.

// IndexedFile pairs a workspace-relative path with the modification time of the
// content that was indexed.
type IndexedFile struct {
	Path string
	// ModTimeMs must be the mtime observed *before* the file was read. Recorded
	// afterwards, a write that landed mid-read would be indistinguishable from the
	// version actually indexed.
	ModTimeMs int64
}

// MarkFilesIndexed records which version of each file is now in the index.
func (s *Store) MarkFilesIndexed(directory string, files []IndexedFile) error {
	if len(files) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`
		INSERT INTO file_index (directory, file_path, source_mtime, indexed_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(directory, file_path) DO UPDATE SET
			source_mtime = excluded.source_mtime,
			indexed_at = excluded.indexed_at`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	now := time.Now().UnixMilli()
	for _, f := range files {
		if _, err := stmt.Exec(directory, filepath.ToSlash(f.Path), f.ModTimeMs, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// LoadIndexedFiles maps each indexed file to the source mtime recorded for it.
func (s *Store) LoadIndexedFiles(directory string) (map[string]int64, error) {
	rows, err := s.db.Query(`SELECT file_path, source_mtime FROM file_index WHERE directory = ?`, directory)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]int64)
	for rows.Next() {
		var path string
		var mtime int64
		if err := rows.Scan(&path, &mtime); err != nil {
			return nil, err
		}
		out[path] = mtime
	}
	return out, rows.Err()
}

// ForgetFiles drops the index bookkeeping for relPaths. It is the companion of
// deleting their facts: a file left in this table would never be reported missing.
func (s *Store) ForgetFiles(directory string, relPaths []string) error {
	if len(relPaths) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare(`DELETE FROM file_index WHERE directory = ? AND file_path = ?`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, rel := range relPaths {
		if _, err := stmt.Exec(directory, filepath.ToSlash(rel)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteFileIndexByDirectory clears the bookkeeping for a whole workspace, for a
// rebuild that is about to re-record every file.
func (s *Store) DeleteFileIndexByDirectory(directory string) error {
	_, err := s.db.Exec(`DELETE FROM file_index WHERE directory = ?`, directory)
	return err
}
