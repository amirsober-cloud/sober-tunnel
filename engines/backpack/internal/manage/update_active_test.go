package manage

import (
	"github.com/backpack/backpack/internal/app"
	"github.com/backpack/backpack/internal/manage/backup"
	"testing"
)

func TestUpdateHealthCheckOnlyCapturedServices(t *testing.T) {
	for _, active := range [][]string{{}, {"deferred.service"}} {
		meta := backup.SnapshotMeta{ActiveBackpackServices: active, ActiveCamouflage: []string{}}
		if bad := meta.HealthFailures([]string{app.MonitorService, app.WebUIService, "deferred.service"}, nil); len(bad) != 0 {
			t.Fatalf("unexpected checks: %v", bad)
		}
	}
}
