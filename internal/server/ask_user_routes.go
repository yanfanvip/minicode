package server

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/prasenjeet-symon/minicode/internal/askuser"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

func (s *Server) handleAskUserReply(w http.ResponseWriter, r *http.Request) {
	sessionID := session.SessionID(chi.URLParam(r, "sessionID"))
	if _, ok := s.requestWorkspaceForSession(w, r, sessionID); !ok {
		return
	}
	if s.askUser == nil {
		http.Error(w, "ask_user not available", http.StatusServiceUnavailable)
		return
	}

	var input struct {
		CallID     string `json:"callId"`
		OptionID   string `json:"optionId"`
		CustomText string `json:"customText"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	// Prefer body callId; fall back to path param for older clients.
	callID := strings.TrimSpace(input.CallID)
	if callID == "" {
		callID = strings.TrimSpace(chi.URLParam(r, "callID"))
	}
	if callID == "" {
		http.Error(w, "callId is required", http.StatusBadRequest)
		return
	}

	pending, ok := s.askUser.Get(string(sessionID), callID)
	if !ok {
		http.Error(w, "no pending ask_user for this call", http.StatusNotFound)
		return
	}

	optionID := strings.TrimSpace(input.OptionID)
	custom := strings.TrimSpace(input.CustomText)

	if custom != "" || optionID == askuser.CustomOptionID {
		if !pending.Request.AllowCustom {
			http.Error(w, "custom option not allowed", http.StatusBadRequest)
			return
		}
		if custom == "" {
			http.Error(w, "customText is required", http.StatusBadRequest)
			return
		}
		if !s.askUser.Reply(string(sessionID), callID, askuser.Reply{
			OptionID:   askuser.CustomOptionID,
			CustomText: custom,
			Source:     "user",
		}) {
			http.Error(w, "ask_user already resolved", http.StatusConflict)
			return
		}
	} else {
		if optionID == "" {
			http.Error(w, "optionId is required", http.StatusBadRequest)
			return
		}
		valid := false
		for _, o := range pending.Request.Options {
			if o.ID == optionID {
				valid = true
				break
			}
		}
		if !valid {
			http.Error(w, "unknown optionId", http.StatusBadRequest)
			return
		}
		if !s.askUser.Reply(string(sessionID), callID, askuser.Reply{
			OptionID: optionID,
			Source:   "user",
		}) {
			http.Error(w, "ask_user already resolved", http.StatusConflict)
			return
		}
	}

	s.bus.Publish("ask_user.replied", map[string]string{
		"sessionId": string(sessionID),
		"callId":    callID,
	})
	w.WriteHeader(http.StatusNoContent)
}
