package tunhist

import "time"

// Hour is one hourly bucket. Bytes stay cumulative (the value at the end of
// the bucket); UpN of N five-minute checks saw the tunnel up, which is what
// an honest uptime percentage is made of.
type Hour struct {
	T   int64  `json:"t"` // start of the hour, unix seconds
	In  uint64 `json:"in"`
	Out uint64 `json:"out"`
	UpN int    `json:"upN"`
	N   int    `json:"n"`
}

type Transfer struct {
	Sent     uint64 `json:"sent"`
	Received uint64 `json:"received"`
	Total    uint64 `json:"total"`
}

// DailyUsage uses the same reset rule and UTC bucket boundaries as history.
// A cumulative reading needs a predecessor, even at the start of the window.
func DailyUsage(hours []Hour, now time.Time) map[string]Transfer {
	days := make(map[string]Transfer)
	from := now.UTC().AddDate(0, 0, -30).Format(time.DateOnly)
	for i := 1; i < len(hours); i++ {
		a, b := hours[i-1], hours[i]
		if b.T <= a.T || b.T > now.Unix() || b.In < a.In || b.Out < a.Out {
			continue
		}
		day := time.Unix(b.T, 0).UTC().Format(time.DateOnly)
		if day < from {
			continue
		}
		d := days[day]
		d.Sent += b.Out - a.Out
		d.Received += b.In - a.In
		d.Total = d.Sent + d.Received
		days[day] = d
	}
	return days
}
