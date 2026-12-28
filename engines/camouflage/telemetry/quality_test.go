package telemetry

import (
	"encoding/json"
	"testing"
	"time"
)

func TestQualityFreshRequiresSeparatedPoolEvidence(t *testing.T) {
	now := time.Now()
	q := &HubQuality{Taken: now.UnixMilli(), Nodes: []Node{{Alias: "test", TCP: &Pool{Active: 0}, UDP: &Pool{Active: 2}}}, TCPUnavailable: 1}
	if !q.Fresh(now, 1) {
		t.Fatal("valid partial outage not reported")
	}
	if q.Fresh(now.Add(21*time.Second), 1) {
		t.Fatal("stale quality accepted")
	}
	q.TCPUnavailable = 0
	if q.Fresh(now, 1) {
		t.Fatal("aggregate mismatch accepted")
	}
	q.TCPUnavailable = 1
	q.Nodes[0].TCP = nil
	if q.Fresh(now, 1) {
		t.Fatal("missing TCP treated as zero")
	}
	var legacy HubStatus
	if err := json.Unmarshal([]byte(`{"nodes":1,"offline":0}`), &legacy); err != nil {
		t.Fatal(err)
	}
	if legacy.Quality != nil || legacy.Quality.Fresh(now, 1) {
		t.Fatal("legacy snapshot claimed new evidence")
	}
}

func TestOldReaderStillUnderstandsHubSnapshot(t *testing.T) {
	newStatus := HubStatus{Nodes: 1, Offline: 0, Quality: &HubQuality{TCPUnavailable: 1}}
	raw, err := json.Marshal(newStatus)
	if err != nil {
		t.Fatal(err)
	}
	var old struct{ Nodes, Offline int }
	if err := json.Unmarshal(raw, &old); err != nil || old.Nodes != 1 || old.Offline != 0 {
		t.Fatal(err, old)
	}
}
