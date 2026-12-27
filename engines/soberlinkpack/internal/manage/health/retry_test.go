package health

import (
	"testing"
	"time"
)

func TestReconnectBeforeUnitRestart(t *testing.T) {
	start := time.Unix(1, 0)
	var p retryPlan
	for _, s := range []struct {
		at   int
		want retryStep
	}{{0, waitForPeer}, {25, reconnectTransport}, {50, waitForPeer}, {75, waitForPeer}, {100, restartUnit}, {125, waitForPeer}, {275, waitForPeer}, {300, waitForPeer}, {325, reconnectTransport}} {
		if got := p.failed(start.Add(time.Duration(s.at)*time.Second), true); got != s.want {
			t.Fatalf("at %d got %d want %d", s.at, got, s.want)
		}
	}
	p.healthy(start.Add(330 * time.Second))
	if p.soft || p.attempts != 1 {
		t.Fatal("short recovery erased cooldown or kept escalation")
	}
	p.healthy(start.Add(520 * time.Second))
	if p.attempts != 0 || !p.until.IsZero() {
		t.Fatal("stable recovery did not reset backoff")
	}
}
func TestDirectBackoffBounded(t *testing.T) {
	var p retryPlan
	now := time.Unix(0, 0)
	for i := range 7 {
		if p.failed(now, false) != waitForPeer || p.failed(now.Add(wdInterval), false) != restartUnit {
			t.Fatal(i)
		}
		if got := p.until.Sub(now.Add(wdInterval)); got != wdCooldown<<min(i, 3) {
			t.Fatal(got)
		}
		now = p.until
	}
}
