//go:build linux

package manage

import (
	"fmt"
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"sort"
	"sync"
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
func TestWSSPhaseDiagnostic(t *testing.T) {
	if os.Getenv("SOBER_MATCHED_LOAD") != "isolated" { t.Skip("disposable netns only") }
	ifaces, err := net.Interfaces()
	if err != nil || len(ifaces) != 1 || ifaces[0].Name != "lo" { t.Fatal("requires loopback-only netns") }
	preset := os.Getenv("SOBER_MATCHED_PRESET")
	if preset == "" { preset = PresetBalance }
	if preset != PresetBalance && preset != PresetTurbo { t.Fatal("invalid preset") }
	transport := os.Getenv("SOBER_MATCHED_TRANSPORT")
	if transport != "wss" || preset != PresetBalance { t.Fatal("requires Balance WSS") }
	loss, err := strconv.Atoi(os.Getenv("SOBER_MATCHED_LOSS"))
	if err != nil || loss != 5 { t.Fatal("requires five percent random loss") }
	baseline, candidate := os.Getenv("SOBER_MATCHED_BASELINE"), os.Getenv("BACKPACK_CURRENT_BINARY")
	if baseline == "" || candidate == "" || baseline == candidate { t.Fatal("two distinct artifact paths required") }
	proto := "tcp"
	run := func(t *testing.T, target, label, protocol, port string, tlsTarget string, probe func(*testing.T, string)) {
		t.Helper()
		dial := func() (net.Conn, error) { return net.DialTimeout("tcp", target, 8*time.Second) }

		// In the cold case impairment starts before the first local dial.
		// In the established case every connection must complete a clean
		// application exchange before impairment begins. No retry.
		for _, mode := range []string{"cold", "established"} {
			for _, n := range []int{64, 128} {
				name := fmt.Sprintf("%s-%d", mode, n)
				t.Run(name, func(t *testing.T) {
					started := false
					t.Cleanup(func() {
						if !started { return }
						script := os.Getenv("SOBER_MATCHED_NETEM_SCRIPT")
						if out, err := exec.Command("bash", script, "stop", protocol, port).CombinedOutput(); err != nil {
							t.Errorf("random loss cleanup: %v %s", err, out)
						}
					})
					startLoss := func() {
						started = true
						matchedPortCommand(t, "start", protocol, port, strconv.Itoa(loss))
					}
					if mode == "cold" { startLoss() }
					beforeTraffic := func() {}
					if mode == "established" { beforeTraffic = startLoss }
					diagnosticSustained(t, label, mode, n, port, dial, beforeTraffic, func() {
						if tlsTarget != "" { probe(t, label+"-"+name) }
					})
					stats := matchedPortCommand(t, "stats")
					drop := regexp.MustCompile(`dropped ([0-9]+)`).FindStringSubmatch(stats)
					sent := regexp.MustCompile(`Sent [0-9]+ bytes ([0-9]+) pkt`).FindStringSubmatch(stats)
					if len(drop) != 2 || len(sent) != 2 || drop[1] == "0" || sent[1] == "0" {
						t.Errorf("missing classified packets/drop evidence: %s", stats)
					}
					t.Logf("PHASE_NETEM path=%s stage=%s configured_loss=%d stats=%s", label, name, loss, strings.TrimSpace(stats))
				})
			}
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


// Phase-specific diagnostics deliberately retain the 8-second transfer deadline,
// 30 x 32 KiB cadence, exact echo verification, and no retry of the original lab.
type phaseExchangeResult struct {
	elapsed time.Duration
	read, written int
	err error
}

func phaseEcho(conn net.Conn, payload []byte, snapshot func()) phaseExchangeResult {
	start := time.Now()
	var r phaseExchangeResult
	if err := conn.SetDeadline(start.Add(8*time.Second)); err != nil { r.err=err; return r }
	type writeResult struct { n int; err error }
	wrote := make(chan writeResult, 1)
	go func() {
		n, err := conn.Write(payload)
		if err == nil && n != len(payload) { err = io.ErrShortWrite }
		wrote <- writeResult{n,err}
	}()
	got := make([]byte,len(payload))
	r.read,r.err = io.ReadFull(conn,got)
	r.elapsed=time.Since(start)
	if r.err!=nil {
		snapshot()
		_ = conn.Close()
	}
	w := <-wrote
	r.written=w.n
	if r.err==nil && w.err!=nil { r.err=w.err }
	if r.err==nil && !bytes.Equal(payload,got) { r.err=fmt.Errorf("payload corrupted") }
	if r.err==nil { r.elapsed=time.Since(start) }
	return r
}

func diagnosticSustained(t *testing.T, label, mode string, workers int, outerPort string, dial func()(net.Conn,error), beforeTraffic, probe func()) {
	t.Helper()
	const segments, payloadSize = 30, 32<<10
	type result struct {
		dial, warmup time.Duration
		first []time.Duration
		later []time.Duration
		maxGap time.Duration
		ok, slowFirst, slowLater int
		phase string
		segment, read, written int
		elapsed time.Duration
		err error
	}
	out := make(chan result,workers)
	gate := make(chan struct{})
	var ready sync.WaitGroup
	ready.Add(workers)
	proceed := false
	released := false
	// If setup aborts in the main test goroutine, release all waiters
	// without starting transfers, then collect them before cleanup.
	defer func() {
		if !released {
			close(gate)
			for i:=0;i<workers;i++ { <-out }
		}
	}()
	var once sync.Once
	snapshot := func(){
		once.Do(func(){
			ctx,cancel:=context.WithTimeout(context.Background(),2*time.Second)
			defer cancel()
			filter:=fmt.Sprintf("( sport = :%s or dport = :%s )",outerPort,outerPort)
			data,err:=exec.CommandContext(ctx,"ss","-tin",filter).CombinedOutput()
			if len(data)>24000 { data=data[:24000] }
			t.Logf("PHASE_SOCKET_SNAPSHOT path=%s mode=%s workers=%d error=%v\n%s",label,mode,workers,err,data)
		})
	}
	for worker:=0;worker<workers;worker++ {
		go func(i int){
			var r result
			defer func(){out<-r}()
			// Cold connections start together after the gate. Established
			// connections dial and complete one verified echo before the gate.
			var conn net.Conn
			open := func() bool {
				began:=time.Now()
				var err error
				conn,err=dial()
				r.dial=time.Since(began)
				if err!=nil { r.phase="dial";r.segment=-1;r.elapsed=r.dial;r.err=err;return false }
				return true
			}
			payload := func(segment int) []byte {
				seed:=sha256.Sum256([]byte(fmt.Sprintf("phase:%d:%d",i,segment)))
				return bytes.Repeat(seed[:],payloadSize/len(seed))
			}
			if mode=="established" {
				if !open() {ready.Done();return}
				defer conn.Close()
				x:=phaseEcho(conn,payload(-1),snapshot)
				r.warmup=x.elapsed
				if x.err!=nil {
					r.phase="warmup";r.segment=-1;r.elapsed=x.elapsed;r.read=x.read;r.written=x.written;r.err=x.err
					ready.Done();return
				}
			}
			ready.Done()
			<-gate
			if !proceed {return}
			if mode=="cold" {
				if !open(){return}
				defer conn.Close()
			}
			var lastComplete time.Time
			for segment:=0;segment<segments;segment++ {
				began:=time.Now()
				x:=phaseEcho(conn,payload(segment),snapshot)
				now:=time.Now()
				if !lastComplete.IsZero() {
					if gap:=now.Sub(lastComplete);gap>r.maxGap {r.maxGap=gap}
				}
				if x.err!=nil {
					r.phase="established";if mode=="cold" && segment==0 {r.phase="first-exchange"}
					r.segment=segment;r.elapsed=x.elapsed;r.read=x.read;r.written=x.written;r.err=x.err
					return
				}
				r.ok++
				if mode=="cold" && segment==0 {
					r.first=append(r.first,x.elapsed)
					if x.elapsed>time.Second {r.slowFirst++}
				} else {
					r.later=append(r.later,x.elapsed)
					if x.elapsed>time.Second {r.slowLater++}
				}
				lastComplete=now
				if segment<segments-1 {time.Sleep(max(0,time.Second-time.Since(began)))}
			}
		}(worker)
	}
	ready.Wait()
	beforeTraffic()
	proceed=true
	close(gate)
	released=true
	time.Sleep(2*time.Second)
	probe()
	var dials, warmups, first, later []time.Duration
	var maxGap time.Duration
	ok,slowFirst,slowLater,failed,dialFailed,warmupFailed,firstFailed,establishedFailed:=0,0,0,0,0,0,0,0
	for i:=0;i<workers;i++ {
		r:=<-out
		dials=append(dials,r.dial)
		if mode=="established" && r.phase!="dial" {warmups=append(warmups,r.warmup)}
		first=append(first,r.first...)
		later=append(later,r.later...)
		if r.maxGap>maxGap {maxGap=r.maxGap}
		ok+=r.ok;slowFirst+=r.slowFirst;slowLater+=r.slowLater
		if r.err!=nil {
			failed++
			switch r.phase {case "dial":dialFailed++;case "warmup":warmupFailed++;case "first-exchange":firstFailed++;case "established":establishedFailed++}
			t.Logf("PHASE_FAILURE path=%s mode=%s workers=%d phase=%s segment=%d completed=%d elapsed_ms=%.2f read=%d written=%d err=%v",
				label,mode,workers,r.phase,r.segment,r.ok,float64(r.elapsed.Microseconds())/1000,r.read,r.written,r.err)
		}
	}
	summary := func(kind string, samples []time.Duration) {
		sort.Slice(samples,func(i,j int)bool{return samples[i]<samples[j]})
		pct:=func(q float64)float64{if len(samples)==0{return -1};return float64(samples[int(q*float64(len(samples)-1))].Microseconds())/1000}
		t.Logf("PHASE_LATENCY path=%s mode=%s workers=%d kind=%s samples=%d p50_ms=%.2f p95_ms=%.2f p99_ms=%.2f max_ms=%.2f",label,mode,workers,kind,len(samples),pct(.5),pct(.95),pct(.99),pct(1))
	}
	summary("local-dial",dials);summary("clean-warmup",warmups);summary("first-exchange",first);summary("established",later)
	t.Logf("PHASE_RESULT path=%s mode=%s workers=%d segments_ok=%d segments_expected=%d slow_first=%d slow_established=%d failed_streams=%d dial_fail=%d warmup_fail=%d first_fail=%d established_fail=%d max_gap_ms=%.2f",
		label,mode,workers,ok,workers*segments,slowFirst,slowLater,failed,dialFailed,warmupFailed,firstFailed,establishedFailed,float64(maxGap.Microseconds())/1000)
	if failed!=0 || ok!=workers*segments {t.Errorf("phase diagnostic failures: %d / %d",failed,workers)}
}
