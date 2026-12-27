package webui

import (
	"encoding/json"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/manage"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/tunhist"
	"net/http"
	"time"
)

type usageRow struct {
	Engine string                      `json:"engine"`
	Name   string                      `json:"name"`
	Days   map[string]tunhist.Transfer `json:"days"`
}

func (s *server) handleUsage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		http.Error(w, "GET only", http.StatusMethodNotAllowed)
		return
	}
	now := time.Now().UTC()
	history := tunhist.Load()
	rows := []usageRow{}
	for _, t := range manage.List() {
		row := usageRow{Engine: "BackPack", Name: t.Name}
		if h := history.Tunnels[t.Name]; h != nil {
			row.Days = tunhist.DailyUsage(h.Hourly, now)
		}
		rows = append(rows, row)
	}
	for _, name := range camouflage.Names() {
		row := usageRow{Engine: "Camouflage", Name: name}
		raw, err := camouflage.Traffic(name)
		var snap struct {
			Days       map[string]uint64
			Directions map[string]tunhist.Transfer
		}
		if err == nil && json.Unmarshal(raw, &snap) == nil {
			row.Days = make(map[string]tunhist.Transfer)
			for day, total := range snap.Days {
				d := snap.Directions[day]
				d.Total = total
				row.Days[day] = d
			}
		}
		rows = append(rows, row)
	}
	writeJSON(w, map[string]any{"today": now.Format(time.DateOnly), "rows": rows})
}
