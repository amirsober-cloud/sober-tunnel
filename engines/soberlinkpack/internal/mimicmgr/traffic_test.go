package mimicmgr

import (
	"context"
	"encoding/json"
	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/telemetry"
	"os"
	"testing"
	"time"
)

func TestTrafficIsIsolatedAndDoesNotBecomeAnInstance(t *testing.T) {
	m := testManager(t)
	if err := m.Save(context.Background(), "exit", []byte(`{"role":"foreign"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Traffic("../exit"); err == nil {
		t.Fatal("unsafe name accepted")
	}
	if _, err := m.Traffic("missing"); err == nil {
		t.Fatal("missing instance accepted")
	}
	expected := `{"sent":123,"received":456,"timestamp":1000,"started":1}`
	if err := os.WriteFile(m.configPath("exit")+".traffic.json", []byte(expected), 0600); err != nil {
		t.Fatal(err)
	}
	data, err := m.Traffic("exit")
	if err != nil || string(data) != expected {
		t.Fatalf("%s %v", data, err)
	}
	items, err := m.List(context.Background())
	if err != nil || len(items) != 1 {
		t.Fatalf("%v %v", items, err)
	}
}

func TestTrafficSummaryIncludesStoppedCoreAndDailyUsage(t *testing.T) {
	m := testManager(t)
	if err := m.Save(context.Background(), "exit", []byte(`{"role":"foreign"}`)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.configPath("exit")+".traffic.json", []byte(`{"sent":123,"received":456,"timestamp":1,"days":{"2026-11-21":579}}`), 0600); err != nil {
		t.Fatal(err)
	}
	s := m.TrafficSummary()
	if s.Sent != 123 || s.Received != 456 || s.Total != 1 || s.Running != 0 || s.Days["2026-11-21"] != 579 {
		t.Fatalf("wrong summary: %+v", s)
	}
}

func TestTrafficSummaryCountsOnlyFreshQuality(t *testing.T) {
	m := testManager(t)
	now := time.Now()
	for _, name := range []string{"fresh", "stale", "legacy"} {
		if err := m.Save(context.Background(), name, []byte(`{"role":"iran"}`)); err != nil {
			t.Fatal(err)
		}
		q := &telemetry.HubQuality{Taken: now.UnixMilli(), Nodes: []telemetry.Node{{Alias: "lab", TCP: &telemetry.Pool{}, UDP: &telemetry.Pool{Active: 1}}}, TCPUnavailable: 1}
		if name == "stale" {
			q.Taken = now.Add(-time.Minute).UnixMilli()
		}
		if name == "legacy" {
			q = nil
		}
		snap := struct {
			Timestamp int64                `json:"timestamp"`
			Hub       *telemetry.HubStatus `json:"hub"`
			Sent      uint64               `json:"sent"`
		}{now.UnixMilli(), &telemetry.HubStatus{Nodes: 1, Quality: q}, 1}
		data, err := json.Marshal(snap)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(m.configPath(name)+".traffic.json", data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	got := m.TrafficSummary()
	if got.Running != 3 || got.Sent != 3 || got.Quality == nil || got.Quality.Hubs != 1 ||
		got.Quality.Nodes != 1 || got.Quality.TCPUnavailable != 1 || got.Quality.UDPUnavailable != 0 {
		t.Fatalf("wrong aggregate: %+v, %+v", got, got.Quality)
	}
}
