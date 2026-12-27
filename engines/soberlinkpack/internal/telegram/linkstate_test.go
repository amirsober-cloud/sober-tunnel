package telegram

import (
	"testing"
	"time"
)

func TestLinkEpisodeDebouncesAndRecovers(t *testing.T) {
	var e linkEpisode
	for i, s := range []struct {
		issue  string
		notify bool
	}{{"down", false}, {"", false}, {"down", false}, {"down", true}, {"down", false}, {"", false}, {"", true}, {"", false}} {
		if _, notify := e.observe(s.issue, time.Unix(int64(i)*45, 0)); notify != s.notify {
			t.Fatal(i)
		}
	}
}
func TestQualityRequiresFreshTraffic(t *testing.T) {
	old := repairSample{time.Unix(1, 0), 1000, 100, 10}
	for i, s := range []struct {
		current    repairSample
		valid, bad bool
	}{
		{old, false, false}, {repairSample{time.Unix(60, 0), 2, 0, 0}, false, false},
		{repairSample{time.Unix(60, 0), 1010, 103, 10}, false, false},
		{repairSample{time.Unix(60, 0), 1100, 105, 10}, true, true},
		{repairSample{time.Unix(60, 0), 1100, 104, 10}, false, false},
		{repairSample{time.Unix(60, 0), 1100, 101, 10}, true, false},
	} {
		msg, valid := s.current.quality(old)
		if valid != s.valid || (msg != "") != s.bad {
			t.Fatal(i, msg, valid)
		}
	}
}
