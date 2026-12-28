package telegram

import (
	"context"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/app"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/metrics"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/mimicmgr"
	"sort"
	"strings"
	"time"
)

type linkAlerts struct {
	issues map[string]*linkEpisode
	last   map[string]repairSample
}

func (l *linkAlerts) sample(ctx context.Context, now time.Time, tunnels map[string]bool, lang string) []string {
	if l.issues == nil {
		l.issues = map[string]*linkEpisode{}
		l.last = map[string]repairSample{}
	}
	var msgs []string
	present := map[string]bool{}
	note := func(key, reason string) {
		if l.issues[key] == nil {
			l.issues[key] = &linkEpisode{}
		}
		if issue, changed := l.issues[key].observe(reason, now); changed {
			if issue == "" {
				msgs = append(msgs, "🟢 "+esc(key)+" · "+tr(lang, "warning cleared"))
			} else {
				msgs = append(msgs, "⚠️ "+esc(key)+" · "+tr(lang, issue))
			}
		}
	}
	for name, up := range tunnels {
		key := "Tunnel " + name
		if !up {
			delete(l.last, name)
			continue
		}
		s, err := metrics.Read(app.ConfigDir, name)
		if err != nil || s.KCP == nil || now.Sub(s.Taken) > 90*time.Second || s.Taken.After(now.Add(5*time.Second)) {
			delete(l.last, name)
			continue
		}
		present[key] = true
		k := s.KCP
		next := repairSample{s.Taken, k.PacketsOut, k.Retransmitted, k.Lost}
		old := l.last[name]
		l.last[name] = next
		if reason, ok := next.quality(old); ok {
			note(key, reason)
		}
	}
	for name := range l.last {
		if !tunnels[name] {
			delete(l.last, name)
		}
	}
	scan, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	items, err := mimicmgr.Default.List(scan)
	if err == nil && scan.Err() == nil {
		for _, item := range items {
			key := "Camouflage " + item.Name
			if !item.Active && !item.Failed {
				continue
			}
			present[key] = true
			if reason, known := camouflageHealth(item, now); known {
				// A downgraded engine's aggregate "up" cannot prove a
				// previously observed individual sub-pool has recovered.
				splitWarning := false
				if episode := l.issues[key]; episode != nil {
					switch episode.active {
					case "TCP pool unavailable", "UDP pool unavailable", "TCP and UDP pools unavailable", "live quality unavailable":
						splitWarning = true
					}
				}
				if reason == "" && splitWarning && item.Role == "iran" && (item.Live.Hub == nil || item.Live.Hub.Quality == nil) {
					l.issues[key].unknown()
				} else {
					note(key, reason)
				}
			}
			qualityKey := key + " TCP quality"
			if item.Role == "iran" {
				// Keep an active warning during stale/idle samples, rather than
				// claiming recovery without evidence.
				present[qualityKey] = true
				known := false
				if item.Live != nil && item.Live.AgeMs >= -5000 && item.Live.AgeMs <= 90000 && item.Live.Hub != nil {
					q := item.Live.Hub.Quality
					if q.Fresh(now, item.Live.Hub.Nodes) {
						var reason string
						reason, known = camouflageQuality(q)
						if known {
							note(qualityKey, reason)
						}
					}
				}
				if !known && l.issues[qualityKey] != nil {
					l.issues[qualityKey].unknown()
				}
			}
		}
	} else {
		for key := range l.issues {
			if strings.HasPrefix(key, "Camouflage ") {
				present[key] = true
				l.issues[key].unknown()
			}
		}
	}
	for key := range l.issues {
		if !present[key] {
			delete(l.issues, key)
		}
	}
	return msgs
}
func (l *linkAlerts) active() []string {
	var out []string
	for key, e := range l.issues {
		if e.active != "" {
			out = append(out, key+" · "+e.active)
		}
	}
	sort.Strings(out)
	return out
}
