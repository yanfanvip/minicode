package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"github.com/go-chi/chi/v5"
)

func TestWebRootChiURLParam(t *testing.T) {
	var gotID string
	inner := chi.NewRouter()
	inner.Post("/api/session/{sessionID}/prompt", func(w http.ResponseWriter, r *http.Request) {
		gotID = chi.URLParam(r, "sessionID")
		w.WriteHeader(204)
	})
	root := chi.NewRouter()
	root.Mount("/app/minicode", inner)
	req := httptest.NewRequest(http.MethodPost, "/app/minicode/api/session/ses_TEST/prompt", nil)
	rec := httptest.NewRecorder()
	root.ServeHTTP(rec, req)
	if rec.Code != 204 {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if gotID != "ses_TEST" {
		t.Fatalf("sessionID=%q", gotID)
	}
}
