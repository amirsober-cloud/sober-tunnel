package telegram

import "time"

// An episode produces one warning and a single recovery, even when the
// operator leaves the panel closed for days.
type linkEpisode struct {
	pending, active string
	since           time.Time
}

func (e *linkEpisode) observe(reason string, now time.Time) (string, bool) {
	if reason == e.active {
		e.pending = ""
		e.since = time.Time{}
		return "", false
	}
	if e.since.IsZero() || reason != e.pending {
		e.pending = reason
		e.since = now
		return "", false
	}
	if now.Sub(e.since) < 30*time.Second {
		return "", false
	}
	e.active = reason
	e.pending = ""
	e.since = time.Time{}
	return reason, true
}

// Missing observations interrupt the debounce, but never clear a delivered
// warning without evidence. A subsequent fresh observation starts anew.
func (e *linkEpisode) unknown() {
	e.pending = ""
	e.since = time.Time{}
}

type repairSample struct {
	taken               time.Time
	sent, retries, lost uint64
}

func (current repairSample) quality(old repairSample) (string, bool) {
	if old.taken.IsZero() || !current.taken.After(old.taken) || current.sent < old.sent || current.retries < old.retries || current.lost < old.lost {
		return "", false
	}
	packets := current.sent - old.sent
	if packets < 100 {
		return "", false
	}
	pct := 100 * (float64(current.retries-old.retries) + float64(current.lost-old.lost)) / float64(packets)
	if pct >= 5 {
		return "KCP repair rate is at least 5%", true
	}
	return "", pct < 3
}
