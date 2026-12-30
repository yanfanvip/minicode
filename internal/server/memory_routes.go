package server

import (
	"net/http"
)

// ---------- helpers ----------

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// ---------- agentic memory routes ----------
