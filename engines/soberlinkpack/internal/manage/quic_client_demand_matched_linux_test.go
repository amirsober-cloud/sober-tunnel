//go:build linux

package manage

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Each subtest creates fresh processes and an independent clean echo target.
// Only the outer listening port is impaired, not the entry or backend TCP sockets.
func TestQUICClientDemandMatched(t *testing.T) {
	if os.Getenv("SOBER_MATCHED_LOAD") != "isolated" { t.Skip("disposable netns only") }
	ifaces, err := net.Interfaces()
	if err != nil || len(ifaces) != 1 || ifaces[0].Name != "lo" { t.Fatal("requires loopback-only netns") }
	preset := os.Getenv("SOBER_MATCHED_PRESET")
	if preset == "" { preset = PresetBalance }
	final := os.Getenv("SOBER_MATCHED_FINAL") == "isolated"
	if preset != PresetBalance && preset != PresetTurbo { t.Fatal("invalid preset") }
	transport := os.Getenv("SOBER_MATCHED_TRANSPORT")
	if transport != "quic" { t.Fatal("QUIC-only lab") }
	loss, err := strconv.Atoi(os.Getenv("SOBER_MATCHED_LOSS"))
	if err != nil || (loss != 0 && loss != 1 && loss != 3 && loss != 5) { t.Fatal("invalid loss") }
	pool := 0
	if raw := os.Getenv("SOBER_MATCHED_POOL"); raw != "" {
		pool, err = strconv.Atoi(raw)
		if err != nil || (pool != 0 && pool != 1) { t.Fatal("invalid diagnostic pool override") }
	}
	baseline, candidate := os.Getenv("SOBER_MATCHED_BASELINE"), os.Getenv("BACKPACK_CURRENT_BINARY")
	if baseline == "" || candidate == "" || baseline == candidate { t.Fatal("two distinct binaries required") }
	proto := "tcp"
	if transport == "quic" { proto = "udp" }
	run := func(t *testing.T, target, label, protocol, port string, tlsTarget string, probe func(string)) {
		// If setup partly fails, still clean only this isolated namespace.
		t.Cleanup(func(){ _ = exec.Command("bash", os.Getenv("SOBER_MATCHED_NETEM_SCRIPT"), "stop").Run() })
		matchedPortCommand(t, "start", protocol, port, strconv.Itoa(loss))
		workers := []int{32,64,128}
		mixed := strings.HasPrefix(label,"mixed-")
		if mixed && !final { workers = []int{32,64} }
		for _, n := range workers { standbyLoad(t, target, label, n) }
		if loss == 3 && (!mixed || final) {
			dial := func()(net.Conn,error){ return net.DialTimeout("tcp",target,8*time.Second) }
			if transport == "quic" && tlsTarget != "" {
				for _,workers:=range []int{16,32} {standbySustainedWithDial(t,label,workers,dial,nil)}
			}
			standbySustainedWithDial(t,label,64,dial,func(){
				if tlsTarget!="" { probe(label+"-during-load") }
			})
		}
		if tlsTarget != "" { probe(label) }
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
		run(t, backend, fmt.Sprintf("direct-tcp-loss%d", loss), "tcp", port, "", nil)
	})
	// A raw QUIC control separates shared connection congestion from the
	// tunnel's stream scheduling. No transport parameters are weakened.
	if transport == "quic" {
		t.Run("native-quic-control",func(t *testing.T){
			var spec TunnelSpec
			ApplyPreset(&spec,preset)
			addr,dial:=startMatchedNativeQUIC(t,spec)
			_,port,err:=net.SplitHostPort(addr)
			if err!=nil {t.Fatal(err)}
			label:=fmt.Sprintf("native-quic-loss%d",loss)
			matchedPortCommand(t,"start","udp",port,strconv.Itoa(loss))
			t.Cleanup(func(){ _ = exec.Command("bash", os.Getenv("SOBER_MATCHED_NETEM_SCRIPT"), "stop").Run() })
			for _, workers:=range []int{32,64,128} { standbyLoadWithDial(t,label,workers,dial) }
			if loss==3 {
				for _, workers:=range []int{16,32,64} { standbySustainedWithDial(t,label,workers,dial,nil) }
			}
			stats:=matchedPortCommand(t,"stats")
			m:=regexp.MustCompile(`dropped ([0-9]+)`).FindStringSubmatch(stats)
			p:=regexp.MustCompile(`Sent [0-9]+ bytes ([0-9]+) pkt`).FindStringSubmatch(stats)
			if len(m)!=2 || len(p)!=2 || p[1]=="0" || (loss>0 && m[1]=="0") {
				t.Errorf("missing native QUIC impairment evidence: %s",stats)
			}
			t.Logf("MATCHED_NETEM label=%s configured_loss=%d port=%s stats=%s",label,loss,port,stats)
		})
	}
	builds := []struct{ label, server, client string }{{"baseline", baseline, baseline}, {"candidate", candidate, candidate}}
	if loss%2 == 1 || (final && loss == 0 && os.Getenv("SOBER_MATCHED_ORDER") == "candidate-first") { builds[0], builds[1] = builds[1], builds[0] }
	if transport=="quic" {
		// Rolling upgrades must still work when only one peer is upgraded.
		builds=append(builds,
			struct{ label, server, client string }{"mixed-new-server",candidate,baseline},
			struct{ label, server, client string }{"mixed-new-client",baseline,candidate})
	}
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
			if pool != 0 { iran.ConnectionPool = pool }
			iran.LogLevel = "debug"
			iran.SkipOptz = true
			raw := pendingReverseLink(iran, "127.0.0.1", linkExtras{})
			link, err := DecodeShareLink(raw)
			if err != nil { t.Fatal(err) }
			peer, err := kharejFromLink(link, LinkApplyOptions{Name:"matched-client"})
			if err != nil { t.Fatal(err) }
			if pool != 0 { peer.ConnectionPool = pool }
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
			run(t,target,label,proto,strconv.Itoa(port),tlsTarget,func(probeLabel string){matchedTLSBurst(t,tlsTarget,probeLabel,tlsConfig)})
			// The actual server process must have started the intended worker count.
			// Both binaries run in the same disposable namespace and CPU allocation.
			data, err := os.ReadFile(sl)
			if err != nil { t.Fatal(err) }
			workers := min(runtime.NumCPU(),4)
			if build.server == candidate { workers = min(workers*2,8) }
			if !strings.Contains(string(data), fmt.Sprintf("starting %d pairing workers",workers)) {
				t.Errorf("missing intended server pairing workers: want %d",workers)
			}
			t.Logf("MATCHED_PAIR_WORKERS label=%s count=%d pool=%d", label, workers,peer.ConnectionPool)
			if strings.Contains(string(data), "QUIC authenticated server streams enabled") {
				t.Fatal("unexpected peer extension in client-only experiment")
			}
		})
	}
}
