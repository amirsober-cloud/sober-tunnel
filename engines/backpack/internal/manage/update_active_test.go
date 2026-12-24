package manage

import (
	"slices"
	"testing"
	"time"
)

func TestUpdateHealthCheckOnlyCapturedServices(t *testing.T) {
	var checked []string
	bad := unhealthyBackpackServices([]string{"deferred.service"}, []string{"good.service", "bad.service", "deferred.service"}, func(service string, _ time.Duration) bool {
		checked = append(checked, service)
		return service == "good.service"
	})
	if !slices.Equal(checked, []string{"good.service", "bad.service"}) || !slices.Equal(bad, []string{"bad.service"}) {
		t.Fatalf("checked %v, bad %v", checked, bad)
	}
	if bad := unhealthyBackpackServices(nil, []string{}, func(string, time.Duration) bool { t.Fatal("checked a stopped service"); return false }); len(bad) != 0 {
		t.Fatalf("unexpected failures: %v", bad)
	}
}
