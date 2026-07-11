package server

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/prasenjeet-symon/minicode/internal/files"
)

func (s *Server) handleListFileEntries(w http.ResponseWriter, r *http.Request) {
	dir := s.resolveDir(r)
	relPath := r.URL.Query().Get("path")

	entries, err := files.ListEntries(dir, relPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, entries)
}

func (s *Server) handleGetFileStat(w http.ResponseWriter, r *http.Request) {
	dir := s.resolveDir(r)
	relPath := r.URL.Query().Get("path")
	if relPath == "" {
		http.Error(w, "path is required", http.StatusBadRequest)
		return
	}

	stat, err := files.StatFile(dir, relPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, stat)
}

func (s *Server) handleGetFileContent(w http.ResponseWriter, r *http.Request) {
	dir := s.resolveDir(r)
	relPath := r.URL.Query().Get("path")
	if relPath == "" {
		http.Error(w, "path is required", http.StatusBadRequest)
		return
	}

	offset := 0
	limit := 0 // 0 = return entire file (up to MaxReadBytes)
	if v := r.URL.Query().Get("offset"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			offset = n
		}
	}
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	confirmed := r.URL.Query().Get("confirm") == "1" || r.URL.Query().Get("confirm") == "true"

	content, err := files.ReadContent(dir, relPath, offset, limit, confirmed)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, content)
}

func (s *Server) handleSaveFileContent(w http.ResponseWriter, r *http.Request) {
	dir := s.resolveDir(r)
	var req struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if req.Path == "" {
		http.Error(w, "path is required", http.StatusBadRequest)
		return
	}

	stat, err := files.WriteContent(dir, req.Path, req.Content)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, stat)
}

func (s *Server) handleSearchFiles(w http.ResponseWriter, r *http.Request) {
	dir := s.resolveDir(r)
	q := r.URL.Query().Get("q")
	limit := 50
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}

	results, err := files.SearchFiles(dir, q, limit)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, results)
}
