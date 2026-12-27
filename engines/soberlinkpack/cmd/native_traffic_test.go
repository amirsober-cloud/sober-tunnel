package cmd

import (
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/metrics"
	"testing"
)

func TestNativeTrafficSurvivesDeviceRetries(t *testing.T) {
	var totals nativeTraffic
	sample := totals.session()
	sample(100, 40)
	sample(155, 66)
	sample(155, 66)
	sample(7, 70)
	// A replacement may already have more traffic than the last device.
	sample = totals.session()
	sample(250, 110)
	if rx, tx := totals.rx.Load(), totals.tx.Load(); rx != 412 || tx != 180 {
		t.Fatalf("received %d and sent %d, want 412 and 180", rx, tx)
	}
}

func TestNativeTrafficSnapshotSurvivesRestart(t *testing.T) {
	for _, kind := range []string{"awg", "kernel-fou-gre", "kernel-gue-ipip", "kernel-ipip", "kernel-sit", "kernel-xgre"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			for run := uint64(1); run <= 2; run++ {
				var total nativeTraffic
				c := metrics.NewCollector(dir, "demo", kind, "iran", total.rx.Load, total.tx.Load)
				sample := total.session()
				sample(103, 21)
				sample(103, 21)
				sample(900, 205)
				if err := c.Write(); err != nil {
					t.Fatal(err)
				}
				snap, err := metrics.Read(dir, "demo")
				if err != nil || snap.BytesIn != run*900 || snap.BytesOut != run*205 {
					t.Fatalf("run %d: rx %d tx %d err %v", run, snap.BytesIn, snap.BytesOut, err)
				}
			}
		})
	}
}
