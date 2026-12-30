//go:build linux

package manage

import (
    "fmt"
    "net"
    "os"
    "os/exec"
    "path/filepath"
    "testing"
    "time"
)

// Reuse the production setup-link, TLS certificate and real engine fixture.
// The only new behavior is a disposable measurement harness, not a tunnel edit.
func requireSecurityPressureLab(t *testing.T) {
    t.Helper()
    if os.Getenv("SOBER_FAIL2BAN_LAB") != "isolated" { t.Skip("isolated container only") }
    if _, err := os.Stat("/.dockerenv"); err != nil { t.Fatal("requires disposable container") }
    ifs, err := net.Interfaces()
    if err != nil || len(ifs) != 1 || ifs[0].Name != "lo" { t.Fatal("requires loopback-only network") }
}

func TestSecurityMonitorRealPressureLab(t *testing.T) {
    requireSecurityPressureLab(t)
    bin := "/lab/sober-tunnel"
    if os.Getenv("SOBER_SERVER_CPUS") != "" { bin = "/lab/wss-on-server-cpus" }
    dir := t.TempDir()
    port, entry := freeTestPort(t), freeTestPort(t)
    for entry == port { entry = freeTestPort(t) }
    backend := startTestEcho(t, false)
    cert, key := testCertPair(t)
    iran := TunnelSpec{Role:"server", Transport:"wss", Name:"security-lab-server",
        BindAddr:fmt.Sprintf("127.0.0.1:%d", port), Token:randomToken(64),
        Ports:[]string{fmt.Sprintf("%d=%s", entry, backend)}, TLSCert:cert, TLSKey:key}
    ApplyPreset(&iran, PresetBalance)
    iran.SkipOptz = true
    link, err := DecodeShareLink(pendingReverseLink(iran, "127.0.0.1", linkExtras{}))
    if err != nil { t.Fatal(err) }
    peer, err := kharejFromLink(link, LinkApplyOptions{Name:"security-lab-client"})
    if err != nil { t.Fatal(err) }
    peer.SkipOptz = true
    sf, cf := filepath.Join(dir,"server.toml"), filepath.Join(dir,"client.toml")
    writeTestFile(t,sf,iran.Render())
    writeTestFile(t,cf,peer.Render())
    startTestEngine(t,bin,sf,filepath.Join(dir,"server.log"))
    time.Sleep(500*time.Millisecond)
    startTestEngine(t,bin,cf,filepath.Join(dir,"client.log"))
    target := fmt.Sprintf("127.0.0.1:%d",entry)
    if err := awaitTestEcho(target,false,25*time.Second); err != nil { t.Fatal(err) }
    script := exec.Command("python3","/scripts/check-security-pressure.py",target)
    script.Stdout, script.Stderr = os.Stdout, os.Stderr
    if err := script.Run(); err != nil { t.Fatal(err) }
}

// A different process has a separate cache, like the optional Telegram
// monitor; this exercises exactly its jail-only read, without any API token
// or Telegram requests. Alert cadence and cooldown are tested separately.
func TestSecurityMonitorBotSnapshotLab(t *testing.T) {
    requireSecurityPressureLab(t)
    s := SecurityJails()
    if !s.Available || len(s.Jails)!=3 { t.Fatal("real jail snapshot unavailable") }
    for _, j := range s.Jails {
        if j.State!="available" || j.Banned==nil || *j.Banned<60 || !j.Truncated || len(j.Addresses)!=50 {
            t.Fatalf("unexpected jail snapshot for %s: state=%s count_present=%t addresses=%d truncated=%t",j.Name,j.State,j.Banned!=nil,len(j.Addresses),j.Truncated)
        }
    }
    t.Log("SECURITY_BOT_JAIL_ONLY_OK")
}
