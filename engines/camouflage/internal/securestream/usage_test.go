package securestream

import (
	"testing"
	"time"
)

func TestDailyBreakdownAcrossUpgradeAndRestart(t *testing.T) {
	s := trafficSnapshot{Days: map[string]uint64{"2026-10-01": 2, "2026-12-20": 90}}
	now := time.Date(2026, 12, 20, 23, 59, 59, 0, time.UTC)
	s.record(now, dailyTransfer{}, dailyTransfer{7, 3})
	s.record(now, dailyTransfer{7, 3}, dailyTransfer{11, 8})
	s.record(now, dailyTransfer{}, dailyTransfer{1, 2})
	s.record(now.Add(time.Second), dailyTransfer{1, 2}, dailyTransfer{5, 3})
	if len(s.Days) != 2 || s.Days["2026-12-20"] != 112 || s.Days["2026-12-21"] != 5 || s.Directions["2026-12-20"] != (dailyTransfer{12, 10}) || s.Directions["2026-12-21"] != (dailyTransfer{4, 1}) {
		t.Fatal(s)
	}
}
