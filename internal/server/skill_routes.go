package server

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/prasenjeet-symon/minicode/internal/skills"
)

// handleListSkills 列出已安装技能与标准安装目录。
func (s *Server) handleListSkills(w http.ResponseWriter, r *http.Request) {
	list, err := skills.List()
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"dir":    skills.Dir(),
			"skills": []skills.Skill{},
			"error":  err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"dir":    skills.Dir(),
		"skills": list,
	})
}

// handleInstallSkills 从本地路径或网络 URL 安装技能。
// body: {"source":"path","value":"/path/to/skill"} 或 {"source":"url","value":"https://..."}
func (s *Server) handleInstallSkills(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Source string `json:"source"`
		Value  string `json:"value"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if body.Value == "" {
		http.Error(w, "缺少安装来源", http.StatusBadRequest)
		return
	}
	var (
		list []skills.Skill
		err  error
	)
	switch body.Source {
	case "url":
		list, err = skills.InstallFromURL(r.Context(), body.Value)
	case "path", "":
		list, err = skills.InstallFromPath(body.Value)
	default:
		http.Error(w, "source 必须为 path 或 url", http.StatusBadRequest)
		return
	}
	if err != nil {
		slog.Warn("skill install failed", "source", body.Source, "value", body.Value, "err", err)
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	slog.Info("skills installed", "count", len(list), "source", body.Source)
	writeJSON(w, http.StatusOK, map[string]any{"skills": list})
}

// handleUploadSkill 接收 multipart 字段 file（zip）并安装。
func (s *Server) handleUploadSkill(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, skills.MaxCompressedBytes+1<<20)
	if err := r.ParseMultipartForm(skills.MaxCompressedBytes); err != nil {
		http.Error(w, "上传失败或文件过大（zip 上限 50 MiB）", http.StatusBadRequest)
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "缺少 file 字段", http.StatusBadRequest)
		return
	}
	defer file.Close()
	data := make([]byte, 0, 1<<16)
	buf := make([]byte, 1<<16)
	var total int
	for {
		n, rerr := file.Read(buf)
		if n > 0 {
			total += n
			if total > skills.MaxCompressedBytes {
				http.Error(w, "zip 过大（上限 50 MiB）", http.StatusBadRequest)
				return
			}
			data = append(data, buf[:n]...)
		}
		if rerr != nil {
			break
		}
	}
	list, err := skills.InstallFromBytes(data)
	if err != nil {
		slog.Warn("skill upload install failed", "err", err)
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	slog.Info("skills uploaded and installed", "count", len(list))
	writeJSON(w, http.StatusOK, map[string]any{"skills": list})
}

// handleDeleteSkill 删除已安装技能。
func (s *Server) handleDeleteSkill(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	if err := skills.Delete(name); err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	slog.Info("skill deleted", "name", name)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
