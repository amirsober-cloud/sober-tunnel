package pool

import (
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/yamux"
)

func TestTCPQualitySelection(t *testing.T) {
	a, b := selectionSession(t), selectionSession(t)
	b.setLoad(10)
	p := &NodePool{label: "tcp", sessions: []*YamuxSession{a, b}}
	var counters tcpSample
	ok := true
	a.quality.read = func() (tcpSample, bool) { return counters, ok }
	a.quality.observe()
	sample := func(sent, retries uint32, want *YamuxSession) {
		t.Helper()
		counters.sent += sent
		counters.retrans += retries
		a.quality.observe()
		if p.pick(nil) != want {
			t.Fatalf("unexpected choice after %+v", counters)
		}
	}
	sample(5, 5, a)
	sample(1000, 200, a)
	sample(1000, 0, a)
	sample(1000, 200, a)
	sample(1000, 200, b)
	if p.pick([]*YamuxSession{b}) != a {
		t.Fatal("lost fallback")
	}
	p.label = "udp"
	if p.pick(nil) != a {
		t.Fatal("UDP selection changed")
	}
	p.label = "tcp"
	sample(1000, 0, b)
	sample(1000, 10, a)
	sample(1000, 200, a)
	counters = tcpSample{}
	sample(0, 0, a)
	sample(1000, 200, a)
	sample(1000, 200, b)
	ok = false
	sample(0, 0, a)
}

func losingSession(t *testing.T) *YamuxSession {
	s := selectionSession(t)
	var sample tcpSample
	s.quality.read = func() (tcpSample, bool) {
		sample.sent += 1000
		sample.retrans += 200
		return sample, true
	}
	for range 3 {
		s.quality.observe()
	}
	return s
}

func waitQualityDial(t *testing.T, p *NodePool) {
	t.Helper()
	until := time.Now().Add(3 * time.Second)
	for p.dialing.Load() != 0 {
		if time.Now().After(until) {
			t.Fatal("dial stuck")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestTCPQualityReplacement(t *testing.T) {
	old, fresh := losingSession(t), selectionSession(t)
	if _, err := old.session.Ping(); err != nil {
		t.Fatal(err)
	}
	stream, err := old.OpenStream()
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	ready := make(chan struct{})
	p := &NodePool{label: "tcp", maxConnections: 1, minConnections: 1, baseLimitMbps: 100, lifecycle: NewLifecyclePolicy("test"), sessions: []*YamuxSession{old}}
	p.dialer = func() (*yamux.Session, string, error) {
		<-ready
		tcpSockets.Store(fresh.session, sampleReader(func() (tcpSample, bool) { return tcpSample{sent: 20}, true }))
		return fresh.session, "ssh", nil
	}
	p.checkTCPQuality(time.Now())
	if p.dialing.Load() != 1 || p.pick(nil) != old || !old.IsActive() {
		t.Fatal("premature retirement")
	}
	close(ready)
	waitQualityDial(t, p)
	if !old.IsDraining() || len(p.sessions) != 2 || p.activeCountLocked() != 1 || p.pick(nil).session != fresh.session {
		t.Fatal("replacement failed")
	}
	old.mu.Lock()
	old.drainingSince = time.Now().Add(-24 * time.Hour)
	old.mu.Unlock()
	p.evaluateHealthAndScale()
	if old.IsClosed() || p.evictOldestDrainingLocked() {
		t.Fatal("evicted active stream")
	}
	if _, err := stream.Write([]byte("still live")); err != nil {
		t.Fatal(err)
	}
	stream.Close()
	waitEmpty(t, old)
	old.pendingOpens.Add(1)
	p.evaluateHealthAndScale()
	if old.IsClosed() || p.evictOldestDrainingLocked() {
		t.Fatal("pending open lost")
	}
	old.pendingOpens.Add(-1)
	p.evaluateHealthAndScale()
	if !old.IsClosed() || len(p.sessions) != 1 {
		t.Fatal("drained pipe retained")
	}
}

func TestTCPQualityFailureAndCooldown(t *testing.T) {
	old := losingSession(t)
	p := &NodePool{label: "tcp", sessions: []*YamuxSession{old}, maxConnections: 1}
	calls := 0
	p.dialer = func() (*yamux.Session, string, error) {
		calls++
		return nil, "", errors.New("unavailable")
	}
	now := time.Now()
	for _, tc := range []struct {
		after time.Duration
		want  int
	}{{0, 1}, {time.Minute, 1}, {3 * time.Minute, 2}, {10 * time.Minute, 2}} {
		p.checkTCPQuality(now.Add(tc.after))
		waitQualityDial(t, p)
		if calls != tc.want || p.pick(nil) != old || !old.IsActive() {
			t.Fatal(tc, calls)
		}
	}
}

func TestTCPQualityAdmissionGuards(t *testing.T) {
	for _, scenario := range []string{"closed", "missing", "loss", "recovered", "full", "shutdown", "udp", "pending", "belowMin", "budget"} {
		t.Run(scenario, func(t *testing.T) {
			old, fresh := losingSession(t), selectionSession(t)
			p := &NodePool{label: "tcp", maxConnections: 1, baseLimitMbps: 100, lifecycle: NewLifecyclePolicy("test"), sessions: []*YamuxSession{old}, shutdown: make(chan struct{})}
			called := false
			p.dialer = func() (*yamux.Session, string, error) {
				called = true
				if scenario != "missing" {
					tcpSockets.Store(fresh.session, sampleReader(func() (tcpSample, bool) {
						if scenario == "loss" {
							return tcpSample{sent: 30, retrans: 2}, true
						}
						return tcpSample{sent: 30}, true
					}))
				}
				return fresh.session, "ssh", nil
			}
			switch scenario {
			case "full":
				extra := selectionSession(t)
				extra.SetDraining()
				p.sessions = append(p.sessions, extra)
			case "shutdown":
				close(p.shutdown)
			case "udp":
				p.label = "udp"
			case "pending":
				p.dialing.Store(1)
			case "belowMin":
				p.minConnections = 2
			case "budget":
				p.replacement.attempts = 3
			case "closed":
				fresh.Close()
			case "recovered":
				old.quality.weak = false
			}
			switch scenario {
			case "closed", "missing", "loss", "recovered":
				p.dialFor(old)
				if !called || !fresh.IsClosed() {
					t.Fatal("bad candidate retained")
				}
			default:
				p.checkTCPQuality(time.Now())
				if scenario == "pending" {
					p.dialing.Add(-1)
				}
				waitQualityDial(t, p)
				if called {
					t.Fatal("unexpected dial")
				}
			}
			if !old.IsActive() || old.IsClosed() || p.pick(nil) != old {
				t.Fatal("old connection lost")
			}
		})
	}
}

func TestTCPQualityDrainLimits(t *testing.T) {
	old, fresh := losingSession(t), selectionSession(t)
	p := &NodePool{label: "tcp", maxConnections: 2, minConnections: 1, sessions: []*YamuxSession{old}}
	old.quality.observe()
	if !p.hasReplacementRoom() {
		t.Fatal("expected available slot")
	}
	for range 2 {
		s := selectionSession(t)
		s.SetDraining()
		p.sessions = append(p.sessions, s)
	}
	if p.hasReplacementRoom() || p.swapReady(old, fresh) || !old.IsActive() {
		t.Fatal("replacement exceeded draining budget")
	}
	p.sessions[1].Close()
	p.pruneClosedLocked()
	if !p.hasReplacementRoom() {
		t.Fatal("closed session did not release slot")
	}
}

func TestTCPQualityDrainShutdown(t *testing.T) {
	for _, mode := range []string{"manual", "disconnect", "ordinary"} {
		t.Run(mode, func(t *testing.T) {
			s := selectionSession(t)
			stream, err := s.OpenStream()
			if err != nil {
				t.Fatal(err)
			}
			defer stream.Close()
			s.SetDraining()
			s.quality.retired = mode != "ordinary"
			p := &NodePool{label: "tcp", maxConnections: 1, shutdown: make(chan struct{}), sessions: []*YamuxSession{s}}
			switch mode {
			case "manual":
				p.stop()
			case "disconnect":
				s.pendingOpens.Add(1)
				s.session.Close()
				if s.protectedDrain() {
					t.Fatal("dead pipe protected")
				}
				p.replaceClosed()
			case "ordinary":
				s.mu.Lock()
				s.drainingSince = time.Now().Add(-2 * drainHardCeiling)
				s.mu.Unlock()
				p.evaluateHealthAndScale()
			}
			if !s.IsClosed() || len(p.sessions) != 0 {
				t.Fatal("session retained")
			}
		})
	}
}
