package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestProviderConfigWildcardRoutes(t *testing.T) {
	var gotMethod, gotPath, gotID string

	r := chi.NewRouter()
	r.Route("/api", func(r chi.Router) {
		r.Delete("/providers/config/*", func(w http.ResponseWriter, r *http.Request) {
			gotMethod = r.Method
			gotPath = r.URL.Path
			gotID = providerConfigIDFromRequest(r)
			w.WriteHeader(http.StatusNoContent)
		})
	})

	req := httptest.NewRequest(http.MethodDelete, "/api/providers/config/custom/mimo", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	if gotMethod != http.MethodDelete {
		t.Fatalf("method = %q", gotMethod)
	}
	if gotID != "custom/mimo" {
		t.Fatalf("provider id = %q, want custom/mimo (path=%q)", gotID, gotPath)
	}
}

func TestProviderConfigIDFromValidatePath(t *testing.T) {
	r := chi.NewRouter()
	r.Post("/api/providers/config/*", func(w http.ResponseWriter, r *http.Request) {
		id := providerConfigIDFromRequest(r)
		if id != "custom/mimo" {
			t.Fatalf("id = %q, want custom/mimo", id)
		}
	})

	req := httptest.NewRequest(http.MethodPost, "/api/providers/config/custom/mimo/validate", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
}
