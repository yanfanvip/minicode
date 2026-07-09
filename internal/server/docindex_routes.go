package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/prasenjeet-symon/minicode/internal/docindex"
	"github.com/prasenjeet-symon/minicode/internal/indexer"
)

func (s *Server) handleDocIndexBuildStatus(w http.ResponseWriter, r *http.Request) {
	s.docindexMu.Lock()
	running := s.docindexRunning
	progress := s.indexerProgress
	s.docindexMu.Unlock()

	result := map[string]any{"running": running}
	if running && progress != nil {
		total := progress.Total.Load()
		completed := progress.Completed.Load()
		failed := progress.Failed.Load()
		result["total"] = total
		result["completed"] = completed
		result["failed"] = failed
		if total > 0 {
			result["percent"] = int(float64(completed+failed) / float64(total) * 100)
		}
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleBuildDocIndex(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Directory string `json:"directory"`
		Rebuild   bool   `json:"rebuild"`
		Model     string `json:"model,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	dir := input.Directory
	if dir == "" {
		dir = s.resolveDir(r)
	} else {
		dir = NormalizePath(dir)
	}

	ws, err := s.workspace(dir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	s.docindexMu.Lock()
	if s.docindexRunning {
		s.docindexMu.Unlock()
		writeJSON(w, http.StatusConflict, map[string]any{"running": true})
		return
	}
	s.docindexRunning = true
	s.docindexMu.Unlock()

	if input.Rebuild {
		if err := ws.DocindexStore.DeleteAllByPrefix(dir); err != nil {
			s.docindexMu.Lock()
			s.docindexRunning = false
			s.docindexMu.Unlock()
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if deleted, err := ws.NoteStore.DeleteIndexNotes(dir); err != nil {
			slog.Warn("delete index notes on rebuild failed", "dir", dir, "err", err)
		} else if deleted > 0 {
			slog.Info("deleted index notes on rebuild", "dir", dir, "count", deleted)
		}
	}

	docStore := ws.DocindexStore
	go func() {
		defer func() {
			if r := recover(); r != nil {
				slog.Error("docindex build panicked", "dir", dir, "recover", r)
			}
			s.docindexMu.Lock()
			s.docindexRunning = false
			s.indexerProgress = nil
			s.docindexMu.Unlock()
			s.bus.Publish("docindex.built", map[string]string{"directory": dir})
		}()

		idx := indexer.New(dir, docStore, s.loopRunner)
		if input.Model != "" {
			idx = idx.WithModel(input.Model)
		}
		embedder, embedErr := s.docEmbedder()
		if embedErr != nil {
			slog.Warn("doc embedding unavailable during index build", "err", embedErr)
		}
		idx = idx.WithFinalize(docindex.FinalizeOptions{
			WorkspaceDir: dir,
			NoteStore:    ws.NoteStore,
			Embedder:     embedder,
			SectionText: func(docPath string, pageNum int) (string, error) {
				pages, err := indexer.ExtractTextFile(docPath)
				if err != nil {
					return "", err
				}
				if pt, ok := indexer.PageTextByNumber(pages, pageNum); ok {
					return pt.Text, nil
				}
				return "", fmt.Errorf("page %d not found", pageNum)
			},
			ListSections: func(docPath string) ([]docindex.SectionSource, error) {
				pages, err := indexer.ExtractTextFile(docPath)
				if err != nil {
					return nil, err
				}
				out := make([]docindex.SectionSource, len(pages))
				for i, p := range pages {
					out[i] = docindex.SectionSource{
						PageNum:      p.PageNum,
						SectionTitle: p.SectionTitle,
						HeadingLevel: p.HeadingLevel,
						Text:         p.Text,
					}
				}
				return out, nil
			},
			OnNotesSynced: func(_ string, count int) {
				if count > 0 {
					s.bus.Publish("notes.synced", map[string]any{"directory": dir, "count": count})
				}
			},
		})

		// Store progress tracker so the status endpoint can report progress.
		s.docindexMu.Lock()
		s.indexerProgress = idx.Progress()
		s.docindexMu.Unlock()

		if err := idx.Run(context.Background()); err != nil {
			slog.Error("docindex build failed", "dir", dir, "err", err)
		}
	}()

	writeJSON(w, http.StatusAccepted, map[string]any{"running": true})
}

func (s *Server) handleListIndexedDocs(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}
	docs, err := ws.DocindexStore.ListDocsEnriched(ws.Dir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if docs == nil {
		docs = []*docindex.DocSummary{}
	}
	writeJSON(w, http.StatusOK, docs)
}

func (s *Server) handleGetIndexedDoc(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}
	docPath := strings.TrimSpace(r.URL.Query().Get("path"))
	if docPath == "" {
		http.Error(w, "path is required", http.StatusBadRequest)
		return
	}
	if !filepath.IsAbs(docPath) {
		docPath = filepath.Join(ws.Dir, filepath.FromSlash(docPath))
	}
	docPath = filepath.Clean(docPath)
	if !strings.HasPrefix(docPath, filepath.Clean(ws.Dir)+string(filepath.Separator)) && docPath != filepath.Clean(ws.Dir) {
		http.Error(w, "path outside workspace", http.StatusBadRequest)
		return
	}
	detail, err := ws.DocindexStore.GetDocDetail(docPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if detail == nil {
		http.Error(w, "document not indexed", http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleDocIndexSearch(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}
	var input struct {
		Query  string `json:"query"`
		Subdir string `json:"subdir"`
		TopK   int    `json:"topK"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(input.Query) == "" {
		http.Error(w, "query is required", http.StatusBadRequest)
		return
	}
	embedder, err := s.docEmbedder()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	prefix := ws.Dir
	if input.Subdir != "" {
		prefix = filepath.Join(ws.Dir, filepath.FromSlash(input.Subdir))
	}
	hits, err := ws.DocindexStore.SemanticSearch(r.Context(), embedder, prefix, input.Query, input.TopK)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if hits == nil {
		hits = []docindex.SearchResult{}
	}
	writeJSON(w, http.StatusOK, hits)
}

func (s *Server) handleListExcludes(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}
	if err := ws.DocindexStore.SeedDefaultExcludes(ws.Dir); err != nil {
		slog.Warn("seed excludes failed", "err", err)
	}
	entries, err := ws.DocindexStore.ListExcludes(ws.Dir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if entries == nil {
		entries = []*docindex.ExcludeEntry{}
	}
	writeJSON(w, http.StatusOK, entries)
}

func (s *Server) handleAddExclude(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Directory string `json:"directory"`
		Pattern   string `json:"pattern"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	if input.Pattern == "" {
		http.Error(w, "pattern is required", http.StatusBadRequest)
		return
	}
	if input.Directory == "" {
		input.Directory = s.resolveDir(r)
	} else {
		input.Directory = NormalizePath(input.Directory)
	}
	ws, err := s.workspace(input.Directory)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	e, err := ws.DocindexStore.AddExclude(input.Directory, input.Pattern)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusCreated, e)
}

func (s *Server) handleDeleteExclude(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}
	if err := ws.DocindexStore.DeleteExclude(chi.URLParam(r, "id")); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
