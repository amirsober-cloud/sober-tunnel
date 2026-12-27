package webui

import (
	"encoding/json"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/app"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/portaudit"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/portguard"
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

func (s *server) handlePortReservations(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	switch r.Method {
	case http.MethodGet:
		ports, err := portguard.Reserved()
		if err != nil {
			http.Error(w, "Cannot read reserved ports", 500)
			return
		}
		policy, err := portguard.Current()
		if err != nil {
			http.Error(w, "Cannot determine protected ports", 500)
			return
		}
		writeJSON(w, map[string]any{"ports": ports, "protected": policy})
	case http.MethodPost:
		var request struct {
			Ports []int `json:"ports"`
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil {
			http.Error(w, "Invalid reservation list", 400)
			return
		}
		if request.Ports == nil || portguard.Validate(request.Ports) != nil {
			http.Error(w, "Enter up to 256 TCP ports from 1 to 65535", 400)
			return
		}
		data, _ := json.Marshal(request.Ports)
		if err := app.WriteFileAtomic(portguard.File, data, 0600); err != nil {
			http.Error(w, "Cannot save reserved ports", 500)
			return
		}
		writeJSON(w, request)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}
