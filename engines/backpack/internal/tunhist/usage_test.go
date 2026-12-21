package tunhist

import (
	"testing"
	"time"
)

func TestUsageAcrossMidnightAndReset(t *testing.T) {
	now := time.Date(2026, 12, 21, 2, 0, 0, 0, time.UTC)
	h := func(offset int, in, out uint64) Hour {
		return Hour{T: now.Add(time.Duration(offset) * time.Hour).Unix(), In: in, Out: out}
	}
	days := DailyUsage([]Hour{h(-4, 10, 20), h(-3, 15, 22), h(-2, 17, 28), h(-1, 1, 2), h(0, 4, 3), h(1, 100, 100)}, now)
	if len(days) != 2 || days["2026-12-20"] != (Transfer{2, 5, 7}) || days["2026-12-21"] != (Transfer{7, 5, 12}) {
		t.Fatal(days)
	}
}
