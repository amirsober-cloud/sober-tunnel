//go:build manualvalidation && linux

package manage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/app"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/manage/backup"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/manage/core"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/mimicmgr"
)

// Copied into the pinned pre-branding source tree by the manual CI job so the
// updater being exercised is the old updater, with real old/new executables.
func TestBrandingSystemdUpgrade(t *testing.T) {
	if os.Getenv("SOBER_BRANDING_SYSTEMD") != "github-hosted-disposable" {
		t.Skip("requires a clean disposable systemd runner")
	}
	ctx := context.Background()
	// A real old peer stays up outside systemd and keeps sending fresh
	// requests through the service that is being upgraded or rolled back.
	echo, err := net.Listen("tcp4", "127.0.0.1:31006")
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		for {
			c, err := echo.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); _, _ = io.Copy(c, c) }()
		}
	}()
	clientPath := filepath.Join(t.TempDir(), "peer.toml")
	if err := os.WriteFile(clientPath, []byte(`[client]
remote_addr = "127.0.0.1:31001"
transport = "tcp"
token = "branding-ci-only-test-token"
skip_optz = true
log_level = "error"
`), 0600); err != nil {
		t.Fatal(err)
	}
	client := exec.Command(os.Getenv("SOBER_BRANDING_OLD_MAIN"), "-c", clientPath)
	if err := client.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Process.Kill(); _ = client.Wait() }()
	probe := func() bool {
		conn, err := net.DialTimeout("tcp4", "127.0.0.1:31005", 300*time.Millisecond)
		if err != nil {
			return false
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(500 * time.Millisecond))
		payload := []byte("branding-migration-roundtrip")
		if _, err := conn.Write(payload); err != nil {
			return false
		}
		got := make([]byte, len(payload))
		_, err = io.ReadFull(conn, got)
		return err == nil && bytes.Equal(payload, got)
	}
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("systemctl", args...).CombinedOutput(); err != nil {
			t.Fatalf("systemctl %v: %s (%v)", args, out, err)
		}
	}
	for _, name := range []string{"brandactive", "brandoff"} {
		if err := core.WriteUnit(name); err != nil {
			t.Fatal(err)
		}
	}
	if err := mimicmgr.Default.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	run("daemon-reload")
	run("start", "sober-tunnel-brandactive.service", "sober-mimic-brandactive.service")
	activeIDs := []string{"sober-tunnel-brandactive.service", "sober-mimic-brandactive.service"}
	stoppedIDs := []string{"sober-tunnel-brandoff.service", "sober-mimic-brandoff.service"}
	waitReady := func() {
		t.Helper()
		deadline := time.Now().Add(25 * time.Second)
		for {
			c, err := net.DialTimeout("tcp", "127.0.0.1:31001", 300*time.Millisecond)
			if c != nil {
				c.Close()
			}
			helperErr := mimicmgr.Default.LocalReady(ctx, "brandactive")
			if err == nil && helperErr == nil && probe() {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("main: %v; Camouflage: %v", err, helperErr)
			}
			time.Sleep(250 * time.Millisecond)
		}
		for _, id := range activeIDs {
			run("is-active", "--quiet", id)
		}
		for _, id := range stoppedIDs {
			out, _ := exec.Command("systemctl", "show", "-p", "ActiveState", "--value", id).Output()
			if strings.TrimSpace(string(out)) != "inactive" {
				t.Fatalf("stopped service changed: %s: %s", id, out)
			}
		}
	}
	waitReady()
	// Compare actual executables by content, not version string (this
	// experiment deliberately does not bump the release version).
	digest := func(path string) [32]byte {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return sha256.Sum256(b)
	}
	mainOld, helperOld := digest(app.BinPath), digest(app.NativeBinPath)
	mainNew := digest(os.Getenv("SOBER_BRANDING_CURRENT_MAIN"))
	helperNew := digest(os.Getenv("SOBER_BRANDING_CURRENT_HELPER"))
	if mainOld == mainNew {
		t.Fatal("old and renamed main executable must be distinct")
	}
	paths := []string{"brandactive.toml", "brandoff.toml", "mimic/brandactive.json", "mimic/brandoff.json", "webui.json", "test-owned.crt", "test-owned.key"}
	// Also preserve the TLS identity that the actual old daemon created.
	certs, err := filepath.Glob(filepath.Join(app.ConfigDir, "mimic", "tls-brandactive", "*.pem"))
	if err != nil || len(certs) < 2 {
		t.Fatalf("old service TLS certificate/key not found: %v", err)
	}
	for _, path := range certs {
		p, err := filepath.Rel(app.ConfigDir, path)
		if err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	content := map[string][]byte{}
	modes := map[string]os.FileMode{}
	for _, p := range paths {
		path := filepath.Join(app.ConfigDir, p)
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		st, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		content[p], modes[p] = b, st.Mode().Perm()
	}
	checkFiles := func() {
		t.Helper()
		for p, want := range content {
			path := filepath.Join(app.ConfigDir, p)
			got, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(got, want) {
				t.Fatalf("installed file removed or modified: %s (%v)", p, err)
			}
			st, err := os.Stat(path)
			if err != nil || st.Mode().Perm() != modes[p] {
				t.Fatalf("file mode changed: %s (%v)", p, err)
			}
		}
	}
	// Sample a known-good end-to-end route during restart, then report the
	// longest observed gap. This measures fresh connections, not survival
	// of requests that were in flight when the daemon stopped.
	stopProbe := make(chan struct{})
	type samples struct {
		failed     int
		longestGap time.Duration
	}
	result := make(chan samples, 1)
	go func() {
		var out samples
		last := time.Now()
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stopProbe:
				result <- out
				return
			case <-ticker.C:
				if probe() {
					if gap := time.Since(last); gap > out.longestGap {
						out.longestGap = gap
					}
					last = time.Now()
				} else {
					out.failed++
				}
			}
		}
	}()
	defer func() {
		close(stopProbe)
		out := <-result
		t.Logf("real TCP probe: %d unsuccessful samples, longest interval between successful probes %v", out.failed, out.longestGap)
	}()
	archive := os.Getenv("SOBER_BRANDING_ARCHIVE")
	candidateVersion := versionInArchive(archive)
	if candidateVersion == "" {
		t.Fatal("could not read candidate version from the archive")
	}
	start := time.Now()
	if err := ApplyLocalUpdate(LocalUpdate{Path: archive, Checksums: os.Getenv("SOBER_BRANDING_SUMS"), Version: candidateVersion}, func(s string) { t.Log(s) }); err != nil {
		t.Fatal(err)
	}
	waitReady()
	t.Logf("successful update and local-readiness window: %v (not a packet outage measurement)", time.Since(start))
	if digest(app.BinPath) != mainNew || digest(app.NativeBinPath) != helperNew {
		t.Fatal("candidate binary pair was not installed")
	}
	checkFiles()
	snaps := backup.ListSnapshots()
	if len(snaps) != 1 {
		t.Fatalf("expected one pre-update snapshot, got %d", len(snaps))
	}
	if err := backup.RestoreSnapshot(snaps[0], func(s string) { t.Log(s) }); err != nil {
		t.Fatal(err)
	}
	waitReady()
	if digest(app.BinPath) != mainOld || digest(app.NativeBinPath) != helperOld {
		t.Fatal("rollback did not restore old binary pair")
	}
	checkFiles()
}
