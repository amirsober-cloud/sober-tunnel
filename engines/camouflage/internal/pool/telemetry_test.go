package pool

import (
	"errors"
	"testing"
	"time"
)

func TestQualitySnapshotSeparatesTCPAndUDP(t *testing.T) {
	udp := selectionSession(t)
	hm := NewHubManager()
	hm.pools["lab"] = &nodePools{
		tcp: &NodePool{minConnections: 1},
		udp: &NodePool{minConnections: 1, sessions: []*YamuxSession{udp}},
	}
	view := hm.QualitySnapshot("lab", time.Now())
	if view.TCP.Active != 0 || view.UDP.Active != 1 {
		t.Fatalf("wrong subpool availability: %+v %+v", view.TCP, view.UDP)
	}
	if hm.GetStats("lab").ActiveConns != 1 {
		t.Fatal("legacy aggregate changed")
	}
	if hm.QualitySnapshot("missing", time.Now()).TCP != nil {
		t.Fatal("unknown pool returned a false zero")
	}
	if view.UDP.RTT != nil || view.TCP.Retransmission != nil {
		t.Fatal("fabricated a kernel sample")
	}
}

func TestQualityTelemetryIsPassiveAndExpires(t *testing.T) {
	s := selectionSession(t)
	np := &NodePool{minConnections: 1, sessions: []*YamuxSession{s}}
	sample := tcpSample{}
	available := true
	calls := 0
	s.quality.read = func() (tcpSample, bool) { calls++; return sample, available }
	s.quality.observe()
	sample = tcpSample{sent: 200, retrans: 30, rttUS: 120000, variationUS: 4000}
	s.quality.observe()
	sample.sent += 200
	sample.retrans += 30
	s.quality.observe()
	now := time.Now()
	view := np.qualitySnapshot(now)
	if calls != 3 || view.RTT == nil || view.RTT.MeanUS != 120000 || view.RTT.VariationUS != 4000 ||
		view.Retransmission == nil || view.Retransmission.Sent != 200 || view.Retransmission.Retransmitted != 30 || view.FreshWeak != 1 {
		t.Fatalf("wrong passive sample: %+v, calls=%d", view, calls)
	}
	stale := np.qualitySnapshot(now.Add(21 * time.Second))
	if stale.RTT != nil || stale.Retransmission != nil || stale.FreshWeak != 0 {
		t.Fatal("stale samples rendered")
	}
	s.quality.observe()
	idle := np.qualitySnapshot(time.Now())
	if idle.Retransmission != nil || idle.FreshWeak != 0 {
		t.Fatal("idle treated as new retransmission evidence")
	}
	available = false
	s.quality.observe()
	if np.qualitySnapshot(time.Now()).RTT != nil {
		t.Fatal("missing socket left a fresh sample")
	}
}

func TestPoolTelemetryTracksAdmissionAndObservedRefill(t *testing.T) {
	s := selectionSession(t)
	now := time.Now()
	p := &NodePool{minConnections: 1}
	p.observeEmptyLocked(now)
	if p.emptyEpisodes != 0 {
		t.Fatal("startup marked as outage")
	}
	p.sessions = []*YamuxSession{s}
	p.observeAdmittedLocked(now)
	p.sessions = nil
	p.observeEmptyLocked(now.Add(time.Second))
	p.observeEmptyLocked(now.Add(2 * time.Second))
	p.recordAdmission(errors.New("synthetic"))
	p.sessions = []*YamuxSession{s}
	p.observeAdmittedLocked(now.Add(3 * time.Second))
	p.recordAdmission(nil)
	view := p.qualitySnapshot(now.Add(3 * time.Second))
	if view.AdmissionOK != 1 || view.AdmissionFailed != 1 || view.EmptyEpisodes != 1 ||
		view.Recoveries != 1 || view.LastRecoveryMS == nil || *view.LastRecoveryMS != 2000 {
		t.Fatalf("telemetry wrong: %+v", view)
	}
}
