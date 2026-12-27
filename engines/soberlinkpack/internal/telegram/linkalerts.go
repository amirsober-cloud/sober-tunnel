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
			switch {
			case item.Failed:
				note(key, "systemd service failed")
			case item.Live == nil || item.Live.AgeMs < 0 || item.Live.AgeMs > 90000:
				note(key, "live metrics unavailable")
			case item.Live.Hub != nil && item.Live.Hub.Offline > 0:
				if item.Live.Hub.Offline == item.Live.Hub.Nodes {
					note(key, "no connected exit nodes")
				} else {
					note(key, "some exit nodes have no active connection")
				}
			case item.Role != "iran" || item.Live.Hub != nil:
				note(key, "")
			}
		}
	} else {
		for key := range l.issues {
			if strings.HasPrefix(key, "Camouflage ") {
				present[key] = true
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
