package backup

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/app"
	"strings"
	"testing"
	"time"
)

func TestSnapshotActiveSetDistinguishesLegacyAndStopped(t *testing.T) {
	var legacy, empty SnapshotMeta
	if err := json.Unmarshal([]byte(`{"version":"old"}`), &legacy); err != nil {
		t.Fatal(err)
	}
	if legacy.ActiveBackpackServices != nil || legacy.ActiveCamouflage != nil {
		t.Fatal("legacy snapshot must have unknown state")
	}
	b, err := json.Marshal(SnapshotMeta{ActiveBackpackServices: []string{}, ActiveCamouflage: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(b, &empty); err != nil {
		t.Fatal(err)
	}
	if empty.ActiveCamouflage == nil || len(empty.ActiveCamouflage) != 0 || empty.ActiveBackpackServices == nil || len(empty.ActiveBackpackServices) != 0 {
		t.Fatal("known empty set lost")
	}
}

func TestLocalReadinessRequiresStableRecovery(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	calls := 0
	err := waitStable(ctx, time.Millisecond, func(context.Context) error {
		calls++
		if calls == 2 {
			return errors.New("starting")
		}
		return nil
	})
	if err != nil || calls != 4 {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	err = waitStable(ctx, time.Millisecond, func(context.Context) error {
		stop()
		return errors.New("local listener down")
	})
	if err == nil || !strings.Contains(err.Error(), "local listener down") {
		t.Fatal(err)
	}
}

func TestFailedRestartSurvivesHealthCheck(t *testing.T) {
	meta := SnapshotMeta{ActiveBackpackServices: []string{}, ActiveCamouflage: []string{}}
	const reason = "sober-mimic-live.service restart: exit status 1"
	bad := meta.HealthFailures([]string{app.WebUIService, app.MonitorService}, []string{reason})
	if len(bad) != 1 || bad[0] != reason {
		t.Fatal(bad)
	}
}

func TestSnapshotActiveFallbackOnlyForMissingEngine(t *testing.T) {
	meta := SnapshotMeta{ActiveBackpackServices: []string{}}
	calls := 0
	backpack := func() []string { t.Fatal("overwrote empty list"); return nil }
	camouflage := func(context.Context) ([]string, error) { calls++; return []string{"live"}, nil }
	if err := meta.fillLegacyActiveSets(backpack, camouflage); err != nil || len(meta.ActiveCamouflage) != 1 || meta.ActiveCamouflage[0] != "live" {
		t.Fatal(meta, err)
	}
	meta.ActiveCamouflage = []string{}
	if err := meta.fillLegacyActiveSets(backpack, camouflage); err != nil || calls != 1 || len(meta.ActiveCamouflage) != 0 {
		t.Fatal(meta, err)
	}
}
