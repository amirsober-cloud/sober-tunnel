//go:build linux

package manage

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Each subtest creates fresh processes and an independent clean echo target.
// Only the outer listening port is impaired, not the entry or backend TCP sockets.
func TestWSSFixedLoss(t *testing.T) {
	if os.Getenv("SOBER_MATCHED_LOAD") != "isolated" { t.Skip("disposable netns only") }
	ifaces, err := net.Interfaces()
	if err != nil || len(ifaces) != 1 || ifaces[0].Name != "lo" { t.Fatal("requires loopback-only netns") }
	preset := os.Getenv("SOBER_MATCHED_PRESET")
	if preset == "" { preset = PresetBalance }
	if preset != PresetBalance && preset != PresetTurbo { t.Fatal("invalid preset") }
	transport := os.Getenv("SOBER_MATCHED_TRANSPORT")
	if transport != "wss" || preset != PresetBalance { t.Fatal("requires Balance WSS") }
	loss, err := strconv.Atoi(os.Getenv("SOBER_MATCHED_LOSS"))
	if err != nil || loss != 5 { t.Fatal("requires five percent fixed loss") }
	baseline, candidate := os.Getenv("SOBER_MATCHED_BASELINE"), os.Getenv("BACKPACK_CURRENT_BINARY")
	if baseline == "" || candidate == "" || baseline == candidate { t.Fatal("two distinct binaries required") }
	proto := "tcp"
	run := func(t *testing.T, target, label, protocol, port string, tlsTarget string, probe func(*testing.T, string)) {
		t.Helper()
		dial := func() (net.Conn, error) { return net.DialTimeout("tcp", target, 8*time.Second) }
		// Restart the classifier and its drop counters before every workload.
		// Equal offsets and periodic packet-ordinal drops reduce random loss
		// variation; scheduling and segmentation can still change packet order.
		stage := func(name string, workload func(*testing.T)) {
			t.Run(name, func(t *testing.T) {
				t.Cleanup(func() {
					script := os.Getenv("SOBER_MATCHED_NETEM_SCRIPT")
					if out, err := exec.Command("bash", script, "stop", protocol, port).CombinedOutput(); err != nil {
						t.Errorf("fixed loss cleanup: %v %s", err, out)
					}
				})
				matchedPortCommand(t, "start", protocol, port, strconv.Itoa(loss))
				workload(t)
				stats := matchedPortCommand(t, "stats")
				pattern := regexp.MustCompile(`FIXED_LOSS dir=(dst|src) total=([0-9]+) dropped=([0-9]+)`)
				matches := pattern.FindAllStringSubmatch(stats, -1)
				if len(matches) != 2 || matches[0][1] == matches[1][1] {
					t.Errorf("missing direction counters: %s", stats)
				}
				for _, m := range matches {
					total, _ := strconv.Atoi(m[2])
					dropped, _ := strconv.Atoi(m[3])
					delta := total - 20*dropped
					// One boundary packet is allowed because each direction
					// starts at a specified offset in the period.
					if total < 20 || dropped == 0 || delta < -20 || delta > 20 {
						t.Errorf("not approximately one-in-twenty: %v", m)
					}
				}
				t.Logf("FIXED_STAGE path=%s stage=%s phase=%s %s", label, name, os.Getenv("SOBER_FIXED_PHASE"), strings.TrimSpace(stats))
			})
		}
		for _, n := range []int{64, 128} {
			stage(fmt.Sprintf("fresh-%d", n), func(t *testing.T) { standbyLoad(t, target, label, n) })
		}
		for _, n := range []int{64, 128} {
			stage(fmt.Sprintf("steady-%d", n), func(t *testing.T) {
				standbySustainedWithDial(t, label, n, dial, func(){
					if tlsTarget != "" { probe(t, label+fmt.Sprintf("-steady-%d", n)) }
				})
			})
		}

	}
	t.Run("direct-tcp-control", func(t *testing.T) {
		backend := startTestEcho(t, false)
		_, port, err := net.SplitHostPort(backend)
		if err != nil { t.Fatal(err) }
		run(t, backend, fmt.Sprintf("direct-tcp-loss%d", loss), "tcp", port, "", nil)
	})
	builds := []struct{ label, server, client string }{{"baseline", baseline, baseline}, {"candidate", candidate, candidate}}
	if loss%2 == 1 { builds[0], builds[1] = builds[1], builds[0] }
	for _, build := range builds {
		t.Run(build.label, func(t *testing.T) {
			dir := t.TempDir()
			port, entry := freeTestPort(t), freeTestPort(t)
			for entry == port { entry = freeTestPort(t) }
			backend := startTestEcho(t, false)
			cert, key := testCertPair(t)
			tlsEntry := freeTestPort(t)
			for tlsEntry == entry || tlsEntry == port { tlsEntry = freeTestPort(t) }
			tlsBackend, tlsConfig := startMatchedTLSEcho(t, cert, key)
			iran := TunnelSpec{Role:"server", Transport:transport, Name:"matched-server",
				BindAddr:fmt.Sprintf("127.0.0.1:%d", port), Token:randomToken(64),
				Ports:[]string{fmt.Sprintf("%d=%s", entry, backend), fmt.Sprintf("%d=%s",tlsEntry,tlsBackend)}, TLSCert:cert, TLSKey:key}
			ApplyPreset(&iran, preset)
			iran.LogLevel = "debug"
			iran.SkipOptz = true
			raw := pendingReverseLink(iran, "127.0.0.1", linkExtras{})
			link, err := DecodeShareLink(raw)
			if err != nil { t.Fatal(err) }
			peer, err := kharejFromLink(link, LinkApplyOptions{Name:"matched-client"})
			if err != nil { t.Fatal(err) }
			peer.SkipOptz = true
			peer.LogLevel = "debug"
			sf, cf := filepath.Join(dir,"server.toml"), filepath.Join(dir,"client.toml")
			writeTestFile(t,sf,iran.Render())
			writeTestFile(t,cf,peer.Render())
			sl, cl := filepath.Join(dir,"server.log"), filepath.Join(dir,"client.log")
			startTestEngine(t,build.server,sf,sl)
			time.Sleep(500*time.Millisecond)
			startTestEngine(t,build.client,cf,cl)
			t.Cleanup(func(){
				if t.Failed(){
    for _, path := range []string{sl,cl} {
        data,_ := os.ReadFile(path)
        matches := []string{}
        for _, line := range strings.Split(string(data),"\n"){
            lower := strings.ToLower(line)
            if strings.Contains(lower,"warn") || strings.Contains(lower,"error") || strings.Contains(lower,"timeout") || strings.Contains(lower,"reset") { matches=append(matches,line) }
        }
        t.Logf("MATCHED_ENGINE_LOG %s matching_lines=%d",filepath.Base(path),len(matches))
        for i,line := range matches { if i>=40 { break }; t.Log(line) }
        t.Logf("%s tail: %s",filepath.Base(path),tail(data))
    }
}
			})
			target:=fmt.Sprintf("127.0.0.1:%d",entry)
			if err := awaitTestEcho(target,false,25*time.Second); err!=nil { t.Fatalf("clean readiness: %v",err) }
			label:=fmt.Sprintf("%s-%s-loss%d",build.label,transport,loss)
			t.Logf("MATCHED_CASE label=%s preset=%s channel=%d pool=%d",label,preset,iran.ChannelSize,iran.ConnectionPool)
			tlsTarget := fmt.Sprintf("127.0.0.1:%d",tlsEntry)
			run(t,target,label,proto,strconv.Itoa(port),tlsTarget,func(t *testing.T, probeLabel string){matchedTLSBurst(t,tlsTarget,probeLabel,tlsConfig)})
		})
	}
}
