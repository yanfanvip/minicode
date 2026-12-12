package server

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

// maxUploadBytes caps the size of a single uploaded file (base64-encoded bytes).
const maxUploadBytes = 15 << 20 // 15 MiB

// handleUploadFile receives a file (multipart or raw base64 JSON) and persists it
// as a PartFile on a new user message attached to the given session. The upload
// creates a message so the file becomes part of the conversation history and is
// visible to the model on the next prompt (images) or listed as a file reference
// (non-images). The message is "pending" until the user submits a prompt; the
// prompt handler appends the text part to the same message.
func (s *Server) handleUploadFile(w http.ResponseWriter, r *http.Request) {
	sessionID := session.SessionID(chi.URLParam(r, "sessionID"))
	ws, ok := s.requestWorkspaceForSession(w, r, sessionID)
	if !ok {
		return
	}

	// Parse the upload. Two supported shapes:
	//   1. JSON body: {"fileName": "...", "mediaType": "...", "data": "<base64>"}
	//   2. multipart/form-data: field "file" (raw bytes), optional "fileName"
	var fileName, mediaType string
	var dataBytes []byte

	contentType := r.Header.Get("Content-Type")
	if strings.HasPrefix(contentType, "multipart/form-data") {
		if err := r.ParseMultipartForm(maxUploadBytes); err != nil {
			http.Error(w, "upload too large or malformed (max 15 MiB)", http.StatusBadRequest)
			return
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			http.Error(w, "missing file field", http.StatusBadRequest)
			return
		}
		defer file.Close()
		dataBytes, err = io.ReadAll(io.LimitReader(file, maxUploadBytes))
		if err != nil {
			http.Error(w, "failed to read upload", http.StatusBadRequest)
			return
		}
		fileName = header.Filename
		mediaType = header.Header.Get("Content-Type")
	} else {
		var input struct {
			FileName  string `json:"fileName"`
			MediaType string `json:"mediaType"`
			Data      string `json:"data"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		if input.Data == "" {
			http.Error(w, "data is required", http.StatusBadRequest)
			return
		}
		decoded, err := base64.StdEncoding.DecodeString(input.Data)
		if err != nil {
			http.Error(w, "invalid base64 data", http.StatusBadRequest)
			return
		}
		if len(decoded) > maxUploadBytes {
			http.Error(w, "upload too large (max 15 MiB)", http.StatusBadRequest)
			return
		}
		dataBytes = decoded
		fileName = input.FileName
		mediaType = input.MediaType
	}

	if len(dataBytes) == 0 {
		http.Error(w, "empty file", http.StatusBadRequest)
		return
	}
	if fileName == "" {
		fileName = "upload"
	}

	// 图片在上传入口一次性缩放+重编码（长边 ≤1568）再落库：API 无状态，
	// 历史图片每轮全量重发并按视觉 token 计费，入口压缩从源头降低多轮成本。
	dataBytes, mediaType = shrinkUploadedImage(dataBytes, mediaType)

	// Ensure the session exists.
	sess, err := ws.Store.Get(sessionID)
	if err != nil || sess == nil {
		if err != nil {
			slog.Error("get session for upload", "session", sessionID, "err", err)
		}
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}

	// Create a user message to hold the file part.
	now := session.Now()
	userMsg := &session.MessageInfo{
		ID:        session.NewMessageID(),
		SessionID: sessionID,
		Role:      session.RoleUser,
		Agent:     sess.SessionType,
		CreatedAt: now,
	}
	if err := ws.Store.CreateMessage(userMsg); err != nil {
		slog.Error("create upload message", "session", sessionID, "err", err)
		http.Error(w, "failed to persist upload", http.StatusInternalServerError)
		return
	}

	fileData, _ := json.Marshal(session.FilePartData{
		FileName:  fileName,
		MediaType: mediaType,
		Data:      base64.StdEncoding.EncodeToString(dataBytes),
		Size:      len(dataBytes),
	})
	filePart := &session.Part{
		ID:        session.NewPartID(),
		MessageID: userMsg.ID,
		SessionID: sessionID,
		Type:      session.PartFile,
		Data:      fileData,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := ws.Store.CreatePart(filePart); err != nil {
		slog.Error("create upload part", "session", sessionID, "err", err)
		http.Error(w, "failed to persist upload", http.StatusInternalServerError)
		return
	}

	s.bus.Publish("message.updated", userMsg)

	writeJSON(w, http.StatusOK, map[string]any{
		"messageId": userMsg.ID,
		"partId":    filePart.ID,
		"fileName":  fileName,
		"mediaType": mediaType,
		"size":      len(dataBytes),
	})
}
