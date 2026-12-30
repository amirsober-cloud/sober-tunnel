//go:build linux

package manage

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/tunnel/standby"
)

// This is a disposable test-only service-port owner, not a production
// transport adapter. Each real WSS pair has its own private test ports.
// The public fixture port accepts application traffic for just one pair.
type wssStandbyLab struct {
	addr string
	target, health [3]string
	tlsConfig *tls.Config
	owner standby.Route
	ln net.Listener
	done, closed chan struct{}
	accepted [3]atomic.Int64
}

func (l *wssStandbyLab) probe(ctx context.Context, r standby.Route) standby.Health {
	raw, err := (&net.Dialer{}).DialContext(ctx, "tcp", l.health[r])
	if err != nil {
		return standby.Unhealthy
	}
	defer raw.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = raw.SetDeadline(deadline)
	}
	c := tls.Client(raw, l.tlsConfig)
	if err := c.HandshakeContext(ctx); err != nil {
		return standby.Unhealthy
	}
	var sent, got [64]byte
	if _, err := rand.Read(sent[:]); err != nil {
		return standby.Unknown
	}
	if n, err := c.Write(sent[:]); err != nil || n != len(sent) {
		return standby.Unhealthy
	}
	if _, err := io.ReadFull(c, got[:]); err != nil || got != sent {
		return standby.Unhealthy
	}
	return standby.Healthy
}

func (l *wssStandbyLab) Start(ctx context.Context, r standby.Route) error {
	if l.ln != nil || l.owner != standby.None {
		return fmt.Errorf("a route still owns the service port")
	}
	if l.probe(ctx, r) != standby.Healthy {
		return fmt.Errorf("replacement has no authenticated application readiness")
	}
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", l.addr)
	if err != nil {
		return err
	}
	l.addr, l.ln, l.owner = ln.Addr().String(), ln, r
	l.done, l.closed = make(chan struct{}), make(chan struct{})
	done, target := l.done, l.target[r]
	go func() {
		var sessions sync.WaitGroup
		defer close(done)
		defer sessions.Wait()
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			l.accepted[r].Add(1)
			sessions.Add(1)
			go func() {
				defer sessions.Done()
				defer c.Close()
				up, err := net.DialTimeout("tcp", target, 2*time.Second)
				if err != nil {
					return
				}
				defer up.Close()
				// Bound test-only sockets even if a fixture fails.
				_ = c.SetDeadline(time.Now().Add(25*time.Second))
				_ = up.SetDeadline(time.Now().Add(25*time.Second))
				copied := make(chan struct{})
				go func() {
					defer close(copied)
					_, _ = io.Copy(up, c)
					_ = up.Close()
					_ = c.Close()
				}()
				_, _ = io.Copy(c, up)
				_ = c.Close()
				_ = up.Close()
				<-copied
			}()
		}
	}()
	return nil
}

func (l *wssStandbyLab) Stop(ctx context.Context, r standby.Route) error {
	if l.ln == nil || l.owner != r {
		return fmt.Errorf("unexpected service port owner")
	}
	if err := l.ln.Close(); err != nil {
		return err
	}
	close(l.closed)
	select {
	case <-l.done:
		l.ln, l.owner = nil, standby.None
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (l *wssStandbyLab) observe() standby.Observation {
	health := [3]standby.Health{}
	var wg sync.WaitGroup
	for _, r := range []standby.Route{standby.Primary, standby.Backup} {
		wg.Add(1)
		go func(r standby.Route) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 900*time.Millisecond)
			defer cancel()
			health[r] = l.probe(ctx, r)
		}(r)
	}
	wg.Wait()
	return standby.Observation{At: time.Now(), Primary: health[standby.Primary], Backup: health[standby.Backup]}
}

func awaitLabRoute(t *testing.T, c *standby.Controller, l *wssStandbyLab, want standby.Route, delay time.Duration) {
	t.Helper()
	deadline := time.Now().Add(25*time.Second)
	var window time.Time
	for time.Now().Before(deadline) {
		o := l.observe()
		qualifies := (want == standby.Backup && o.Primary == standby.Unhealthy && o.Backup == standby.Healthy) ||
			(want == standby.Primary && o.Primary == standby.Healthy)
		if !qualifies {
			window = time.Time{}
		} else if window.IsZero() {
			window = o.At
		}
		st, err := c.Step(context.Background(), o)
		if err != nil {
			t.Fatalf("standby policy: %+v %v", st, err)
		}
		if st.Active == want {
			if window.IsZero() || o.At.Sub(window) < delay {
				t.Fatalf("route changed before continuous health window: %+v", st)
			}
			t.Logf("STANDBY_SWITCH active=%d window_ms=%d service=%s", want, o.At.Sub(window).Milliseconds(), l.addr)
			return
		}
		time.Sleep(150*time.Millisecond)
	}
	t.Fatalf("route %d not selected before deadline; state=%+v", want, c.Snapshot())
}

// Two real reverse WSS pairs, one logical service, verified TLS health
// through separate local ports. A real peer is stopped and restarted.
// This does not claim cold-start orchestration, Direct-mode support, or
// continuity of existing sessions after a complete peer outage.
func TestWSSStandbyExclusiveService(t *testing.T) {
	if os.Getenv("SOBER_WSS_STANDBY_LAB") != "isolated" {
		t.Skip("disposable netns only")
	}
	ifaces, err := net.Interfaces()
	if err != nil || len(ifaces) != 1 || ifaces[0].Name != "lo" {
		t.Fatal("requires loopback-only netns")
	}
	bin := os.Getenv("BACKPACK_CURRENT_BINARY")
	if bin == "" {
		t.Fatal("missing test engine")
	}
	preset := os.Getenv("SOBER_STANDBY_PRESET")
	if preset != PresetBalance && preset != PresetTurbo {
		t.Fatal("invalid preset")
	}
	cert, key := testCertPair(t)
	backend := startTestEcho(t, false)
	tlsBackend, tlsConfig := startMatchedTLSEcho(t, cert, key)
	l := &wssStandbyLab{addr:"127.0.0.1:0", tlsConfig: tlsConfig}
	used := map[int]bool{}
	port := func() int {
		for {
			p := freeTestPort(t)
			if !used[p] {
				used[p] = true
				return p
			}
		}
	}
	type pair struct { clientFile, clientLog string; stop func() }
	var pairs [3]pair
	for _, r := range []standby.Route{standby.Primary, standby.Backup} {
		outer, entry, health := port(), port(), port()
		dir := t.TempDir()
		s := TunnelSpec{Role:"server", Transport:"wss", Name:fmt.Sprintf("standby-lab-%d",r),
			BindAddr:fmt.Sprintf("127.0.0.1:%d",outer), Token:randomToken(64),
			Ports:[]string{fmt.Sprintf("%d=%s",entry,backend),fmt.Sprintf("%d=%s",health,tlsBackend)}, TLSCert:cert,TLSKey:key}
		ApplyPreset(&s,preset)
		s.SkipOptz = true
		link, err := DecodeShareLink(pendingReverseLink(s,"127.0.0.1",linkExtras{}))
		if err != nil { t.Fatal(err) }
		peer, err := kharejFromLink(link,LinkApplyOptions{Name:fmt.Sprintf("standby-peer-%d",r)})
		if err != nil { t.Fatal(err) }
		peer.SkipOptz = true
		sf, cf := filepath.Join(dir,"server.toml"),filepath.Join(dir,"client.toml")
		sl, cl := filepath.Join(dir,"server.log"),filepath.Join(dir,"client.log")
		writeTestFile(t,sf,s.Render())
		writeTestFile(t,cf,peer.Render())
		startTestEngine(t,bin,sf,sl)
		time.Sleep(300*time.Millisecond)
		pairs[r] = pair{cf,cl,startTestEngine(t,bin,cf,cl)}
		l.target[r], l.health[r] = fmt.Sprintf("127.0.0.1:%d",entry),fmt.Sprintf("127.0.0.1:%d",health)
		if err := awaitTestEcho(l.target[r],false,25*time.Second); err != nil { t.Fatal(err) }
	}
	cfg := standby.Config{FailoverDelay:2*time.Second,FailbackDelay:4*time.Second,
		MaxSampleGap:3*time.Second,DrainTimeout:5*time.Second,StartTimeout:5*time.Second}
	ctx,cancel := context.WithTimeout(context.Background(),cfg.StartTimeout)
	err = l.Start(ctx,standby.Primary)
	cancel()
	if err != nil { t.Fatal(err) }
	t.Cleanup(func(){
		if l.ln != nil {
			_ = l.ln.Close()
			select { case <-l.done: case <-time.After(26*time.Second): t.Error("test connections did not exit") }
		}
	})
	controller,err := standby.New(cfg,standby.Primary,l)
	if err != nil { t.Fatal(err) }
	entry := l.addr
	standbyLoad(t,entry,"primary-before",128)
	if l.accepted[standby.Backup].Load()!=0 { t.Fatal("backup accepted application traffic before failure") }

	for cycle:=0;cycle<2;cycle++ {
		pairs[standby.Primary].stop()
		awaitLabRoute(t,controller,l,standby.Backup,cfg.FailoverDelay)
		if l.addr!=entry { t.Fatal("service port changed") }
		primaryCount:=l.accepted[standby.Primary].Load()
		standbyLoad(t,entry,fmt.Sprintf("backup-%d",cycle),128)
		if l.accepted[standby.Primary].Load()!=primaryCount { t.Fatal("inactive primary accepted application traffic") }

		// Hold a real backup application connection across the start of
		// failback. Prove it can finish before the service port is rebound.
		held,err:=net.DialTimeout("tcp",entry,2*time.Second)
		if err!=nil { t.Fatal(err) }
		_ = held.SetDeadline(time.Now().Add(20*time.Second))
		if err:=standbyExchange(held,[]byte("before-drain"));err!=nil { held.Close(); t.Fatal(err) }
		released:=make(chan error,1)
		closing:=l.closed
		go func(){
			defer held.Close()
			select {
			case <-closing:
				released<-standbyExchange(held,[]byte("finish-during-drain"))
			case <-time.After(20*time.Second):
				released<-fmt.Errorf("no drain started")
			}
		}()
		p:=&pairs[standby.Primary]
		p.stop=startTestEngine(t,bin,p.clientFile,filepath.Join(filepath.Dir(p.clientLog),fmt.Sprintf("client-recovery-%d.log",cycle)))
		awaitLabRoute(t,controller,l,standby.Primary,cfg.FailbackDelay)
		if err:=<-released; err!=nil { t.Fatal(err) }
		if l.addr!=entry { t.Fatal("service port changed on failback") }
		backupCount:=l.accepted[standby.Backup].Load()
		standbyLoad(t,entry,fmt.Sprintf("primary-after-%d",cycle),128)
		if l.accepted[standby.Backup].Load()!=backupCount { t.Fatal("inactive backup accepted application traffic") }
	}
	ctx,cancel=context.WithTimeout(context.Background(),cfg.DrainTimeout)
	err=l.Stop(ctx,standby.Primary)
	cancel()
	if err!=nil { t.Fatal(err) }
	ln,err:=net.Listen("tcp",entry)
	if err!=nil { t.Fatalf("service port leaked: %v",err) }
	_ = ln.Close()
	t.Logf("STANDBY_LIFECYCLE_OK cycles=2 primary_accepts=%d backup_accepts=%d",l.accepted[standby.Primary].Load(),l.accepted[standby.Backup].Load())
}
