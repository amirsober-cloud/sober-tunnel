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

func matchedPortCommand(t *testing.T, args ...string) string {
	t.Helper()
	script := os.Getenv("SOBER_MATCHED_NETEM_SCRIPT")
	if script == "" { t.Fatal("missing port impairment script") }
	out, err := exec.Command("bash", append([]string{script}, args...)...).CombinedOutput()
	if err != nil { t.Fatalf("port impairment %v: %v %s", args, err, out) }
	return string(out)
}

// Each subtest creates fresh processes and an independent clean echo target.
// Only the outer listening port is impaired, not the entry or backend TCP sockets.
func TestMatchedLoadDiagnostic(t *testing.T) {
	if os.Getenv("SOBER_MATCHED_LOAD") != "isolated" { t.Skip("disposable netns only") }
	ifaces, err := net.Interfaces()
	if err != nil || len(ifaces) != 1 || ifaces[0].Name != "lo" { t.Fatal("requires loopback-only netns") }
	transport := os.Getenv("SOBER_MATCHED_TRANSPORT")
	if transport != "quic" && transport != "wss" { t.Fatal("invalid transport") }
	loss, err := strconv.Atoi(os.Getenv("SOBER_MATCHED_LOSS"))
	if err != nil || (loss != 0 && loss != 1 && loss != 3 && loss != 5) { t.Fatal("invalid loss") }
	baseline, candidate := os.Getenv("SOBER_MATCHED_BASELINE"), os.Getenv("BACKPACK_CURRENT_BINARY")
	if baseline == "" || candidate == "" || baseline == candidate { t.Fatal("two distinct binaries required") }
	proto := "tcp"
	if transport == "quic" { proto = "udp" }
	run := func(t *testing.T, target, label, protocol, port string) {
		// If setup partly fails, still clean only this isolated namespace.
		t.Cleanup(func(){ _ = exec.Command("bash", os.Getenv("SOBER_MATCHED_NETEM_SCRIPT"), "stop").Run() })
		matchedPortCommand(t, "start", protocol, port, strconv.Itoa(loss))
		for _, workers := range []int{32, 64, 128} { standbyLoad(t, target, label, workers) }
		if loss == 3 { standbySustained(t, target, label) }
		stats := matchedPortCommand(t, "stats")
		m := regexp.MustCompile(`dropped ([0-9]+)`).FindStringSubmatch(stats)
		p := regexp.MustCompile(`Sent [0-9]+ bytes ([0-9]+) pkt`).FindStringSubmatch(stats)
		if len(m) != 2 || len(p) != 2 || p[1] == "0" || (loss > 0 && m[1] == "0") {
			t.Errorf("missing classified packets/drop evidence: %s", stats)
		}
		t.Logf("MATCHED_NETEM label=%s configured_loss=%d port=%s stats=%s", label, loss, port, stats)
	}
	t.Run("direct-tcp-control", func(t *testing.T) {
		backend := startTestEcho(t, false)
		_, port, err := net.SplitHostPort(backend)
		if err != nil { t.Fatal(err) }
		run(t, backend, fmt.Sprintf("direct-tcp-loss%d", loss), "tcp", port)
	})
	builds := []struct{ label, bin string }{{"baseline", baseline}, {"candidate", candidate}}
	if loss%2 == 1 { builds[0], builds[1] = builds[1], builds[0] }
	for _, build := range builds {
		t.Run(build.label, func(t *testing.T) {
			dir := t.TempDir()
			port, entry := freeTestPort(t), freeTestPort(t)
			for entry == port { entry = freeTestPort(t) }
			backend := startTestEcho(t, false)
			cert, key := testCertPair(t)
			iran := TunnelSpec{Role:"server", Transport:transport, Name:"matched-server",
				BindAddr:fmt.Sprintf("127.0.0.1:%d", port), Token:randomToken(64),
				Ports:[]string{fmt.Sprintf("%d=%s", entry, backend)}, TLSCert:cert, TLSKey:key}
			ApplyPreset(&iran, PresetBalance)
			iran.SkipOptz = true
			raw := pendingReverseLink(iran, "127.0.0.1", linkExtras{})
			link, err := DecodeShareLink(raw)
			if err != nil { t.Fatal(err) }
			peer, err := kharejFromLink(link, LinkApplyOptions{Name:"matched-client"})
			if err != nil { t.Fatal(err) }
			peer.SkipOptz = true
			sf, cf := filepath.Join(dir,"server.toml"), filepath.Join(dir,"client.toml")
			writeTestFile(t,sf,iran.Render())
			writeTestFile(t,cf,peer.Render())
			sl, cl := filepath.Join(dir,"server.log"), filepath.Join(dir,"client.log")
			startTestEngine(t,build.bin,sf,sl)
			time.Sleep(500*time.Millisecond)
			startTestEngine(t,build.bin,cf,cl)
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
			t.Logf("MATCHED_CASE label=%s preset=balance channel=%d",label,iran.ChannelSize)
			run(t,target,label,proto,strconv.Itoa(port))
		})
	}
}
