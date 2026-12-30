//go:build linux

package manage

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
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
	baseline, candidate := os.Getenv("SOBER_MATCHED_BASELINE"), os.Getenv("BACKPACK_CURRENT_BINARY")
	if baseline == "" || candidate == "" || baseline == candidate { t.Fatal("two distinct binaries required") }
	proto := "tcp"
	if transport == "quic" { proto = "udp" }
	run := func(t *testing.T, target, label, protocol, port string, tlsTarget string, probe func(string), snapshot func(string)) {
		report := func(phase string) {
			if snapshot != nil { snapshot(phase) }
		}
		// If setup partly fails, still clean only this isolated namespace.
		t.Cleanup(func(){ _ = exec.Command("bash", os.Getenv("SOBER_MATCHED_NETEM_SCRIPT"), "stop").Run() })
		matchedPortCommand(t, "start", protocol, port, strconv.Itoa(loss))
		workers := []int{32,64,128}
		mixed := strings.HasPrefix(label,"mixed-")
		if mixed && !final { workers = []int{32,64} }
		for _, n := range workers {
			standbyLoad(t, target, label, n)
			report(fmt.Sprintf("burst%d", n))
		}
		if loss == 3 && (!mixed || final) {
			dial := func()(net.Conn,error){ return net.DialTimeout("tcp",target,8*time.Second) }
			if transport == "quic" && tlsTarget != "" {
				for _,workers:=range []int{16,32} {
					standbySustainedWithDial(t,label,workers,dial,nil)
					report(fmt.Sprintf("sustained%d", workers))
				}
			}
			standbySustainedWithDial(t,label,64,dial,func(){
				if tlsTarget!="" { probe(label+"-during-load") }
			})
			report("sustained64")
		}
		if tlsTarget != "" { probe(label); report("tls") }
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
		run(t, backend, fmt.Sprintf("direct-tcp-loss%d", loss), "tcp", port, "", nil, nil)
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
			offsets := map[string]int{}
			snapshot := func(phase string) {
				for _, path := range []string{sl,cl} {
					data, err := os.ReadFile(path)
					if err != nil { t.Errorf("diagnostic read: %v",err); continue }
					// Only consume complete lines. A log write may still be in progress.
					end := strings.LastIndexByte(string(data),'\n')+1
					if end < offsets[path] { t.Errorf("diagnostic log truncated"); continue }
					chunk := string(data[offsets[path]:end])
					offsets[path] = end
					reportQUICPairDiagnostic(t, label, phase, filepath.Base(path), chunk)
				}
			}
			snapshot("warmup")
			run(t,target,label,proto,strconv.Itoa(port),tlsTarget,func(probeLabel string){matchedTLSBurst(t,tlsTarget,probeLabel,tlsConfig)},snapshot)
			// A diagnostic build without instrumentation is not meaningful.
			for _, side := range []struct{path, binary, marker string}{
				{sl,build.server,"QUIC_PAIR_DIAG"},
				{cl,build.client,"QUIC_STREAM_DIAG"},
			} {
				if side.binary != candidate { continue }
				log,err := os.ReadFile(side.path)
				if err!=nil || !strings.Contains(string(log),side.marker+" event=") {
					t.Errorf("missing candidate diagnostics: %s",filepath.Base(side.path))
				}
			}
			// No negotiation or new signal is introduced: both peers must use the legacy protocol.
			data, err := os.ReadFile(sl)
			if err != nil { t.Fatal(err) }
			if strings.Contains(string(data), "QUIC authenticated server streams enabled") {
				t.Fatal("unexpected peer extension in client-only experiment")
			}
		})
	}
}

 
// Aggregate every event locally before printing counts and percentiles. Logs
// contain durations and queue counts only, never credentials or destinations.
func reportQUICPairDiagnostic(t *testing.T, label, phase, side, data string) {
	t.Helper()
	type group struct { count, empty, retried int; values map[string][]int }
	groups := map[string]*group{}
	for _, line := range strings.Split(data,"\n") {
		pos := strings.Index(line,"QUIC_PAIR_DIAG event=")
		if pos<0 { pos=strings.Index(line,"QUIC_DEMAND_DIAG event=") }
		if pos<0 { pos=strings.Index(line,"QUIC_STREAM_DIAG event=") }
		if pos<0 { pos=strings.Index(line,"QUIC_ARRIVAL_DIAG event=") }
		if pos<0 { continue }
		fields := strings.Fields(line[pos:])
		if len(fields)<2 { continue }
		key := fields[0]+" "+fields[1]
		g := groups[key]
		if g==nil { g=&group{values:map[string][]int{}}; groups[key]=g }
		g.count++
		for _,field := range fields[2:] {
			k,v,ok:=strings.Cut(field,"=")
			if !ok { continue }
			n,err:=strconv.Atoi(v)
			if err!=nil { continue }
			if k=="ready" && n==0 {g.empty++}
			if k=="attempts" && n>1 {g.retried++}
			if strings.HasSuffix(k,"_ms") {g.values[k]=append(g.values[k],n)}
		}
	}
	keys:=make([]string,0,len(groups))
	for k:=range groups {keys=append(keys,k)}
	sort.Strings(keys)
	for _,k:=range keys {
		g:=groups[k]
		durations:=[]string{}
		for _,name:=range []string{"queue_ms","wait_ms","announce_ms","total_ms","age_ms"} {
			ns:=g.values[name]
			if len(ns)==0 {continue}
			sort.Ints(ns)
			durations=append(durations,fmt.Sprintf("%s_p50=%d %s_p95=%d %s_max=%d",name,ns[(len(ns)-1)/2],name,ns[(len(ns)*95+99)/100-1],name,ns[len(ns)-1]))
		}
		t.Logf("QUIC_DIAG_SUMMARY label=%s phase=%s side=%s %s count=%d empty_ready=%d retried=%d %s",label,phase,side,k,g.count,g.empty,g.retried,strings.Join(durations," "))
	}
}
