package webui

import (
	"github.com/backpack/backpack/internal/portaudit"
	"net/http"
)

func (s *server) handlePortAudit(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, portaudit.Scan(r.Context(), camouflage.Dir))
}
