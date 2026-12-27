//go:build manualvalidation

package manage

import (
	"context"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/manage/core"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/mimicmgr"
)

func TestSystemdBundleRollback(t *testing.T) {
	if os.Getenv("SOBER_SYSTEMD_FIXTURE") != "github-hosted" {
		t.Skip("requires a disposable runner")
	}
	ctx := context.Background()
	waitReady := func() {
		t.Helper()
		deadline := time.Now().Add(15 * time.Second)
		for {
			conn, mainErr := net.DialTimeout("tcp4", "127.0.0.1:31001", time.Second)
			if mainErr == nil {
				conn.Close()
			}
			helperErr := mimicmgr.Default.LocalReady(ctx, "cilive")
			if mainErr == nil && helperErr == nil {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("main=%v helper=%v", mainErr, helperErr)
			}
			time.Sleep(250 * time.Millisecond)
		}
	}
	for _, name := range []string{"cilive", "cioff"} {
		if err := core.WriteUnit(name); err != nil {
			t.Fatal(err)
		}
	}
	if err := mimicmgr.Default.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("systemctl", "start", "sober-tunnel-cilive.service", "sober-mimic-cilive.service").CombinedOutput(); err != nil {
		t.Fatalf("start: %s %v", out, err)
	}
	waitReady()
	err := ApplyLocalUpdate(LocalUpdate{Path: os.Getenv("SOBER_TEST_ARCHIVE"), Version: "v9.8.7"}, func(line string) { t.Log(line) })
	if err == nil || !strings.Contains(err.Error(), "rolled back to") || !strings.Contains(err.Error(), "Camouflage cilive") {
		t.Fatalf("expected failed health check and successful rollback, got %v", err)
	}
	waitReady()
}
