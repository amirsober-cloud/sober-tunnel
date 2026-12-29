//go:build linux

package manage

import (
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/config"
)

// Exercise the same edit, renderer, setup link and peer builder the panel uses,
// then interrupt only the primary UDP path between two real processes.
func TestPairedStandbySurvivesPrimaryLoss(t *testing.T) {
	pairedStandby(t, false)
}

func pairedStandby(t *testing.T, stress bool) {
	if testing.Short() {
		t.Skip("starts real engines")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "sober-tunnel")
	if existing := os.Getenv("BACKPACK_CURRENT_BINARY"); existing != "" {
		bin = existing
	} else {
		cmd := exec.Command("go", "build", "-o", bin, "../..")
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
	}
	port, entry := freeTestPort(t), freeTestPort(t)
	upstream := fmt.Sprintf("127.0.0.1:%d", port)
	proxy := fmt.Sprintf("127.0.0.2:%d", port)
	target := fmt.Sprintf("127.0.0.1:%d", entry)
	backend := startTestEcho(t, false)
	// A local relay with independent UDP/TCP sockets at one address. No host
	// firewall rules, privileged networking or third-party endpoints are used.
	udp, err := net.ListenPacket("udp", proxy)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { udp.Close() })
	tcp, err := net.Listen("tcp", proxy)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tcp.Close() })
	var blocked atomic.Bool
	var udpPackets, tcpPaths atomic.Int64
	go func() {
		buf := make([]byte, 65535)
		var client net.Addr
		server, _ := net.ResolveUDPAddr("udp", upstream)
		for {
			n, from, err := udp.ReadFrom(buf)
			if err != nil {
				return
			}
			if blocked.Load() {
				continue
			}
			if from.String() == upstream {
				if client != nil {
					_, _ = udp.WriteTo(buf[:n], client)
				}
			} else {
				client = from
				udpPackets.Add(1)
				_, _ = udp.WriteTo(buf[:n], server)
			}
		}
	}()
	go func() {
		for {
			c, err := tcp.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				s, err := net.DialTimeout("tcp", upstream, time.Second)
				if err != nil {
					return
				}
				defer s.Close()
				tcpPaths.Add(1)
				done := make(chan struct{})
				go func() { _, _ = io.Copy(s, c); s.Close(); close(done) }()
				_, _ = io.Copy(c, s)
				c.Close()
				<-done
			}()
		}
	}()
	cert, key := testCertPair(t)
	iran := TunnelSpec{Role: "server", Name: "standby-server", Transport: "quic", BindAddr: upstream, Token: randomToken(64), Ports: []string{fmt.Sprintf("%d=%s", entry, backend)}, TLSCert: cert, TLSKey: key}
	ApplyPreset(&iran, PresetBalance)
	iran.SkipOptz = true
	list, dwell := "wss", 10
	edit := TunnelEdit{FallbackTransports: &list, FallbackDwell: &dwell}
	if changed, err := edit.editFallbacks(&iran); err != nil || !changed {
		t.Fatalf("edit: %v %v", changed, err)
	}
	if err := prepareFallback(&iran); err != nil {
		t.Fatal(err)
	}
	var saved config.Config
	if _, err := toml.Decode(iran.Render(), &saved); err != nil {
		t.Fatal(err)
	}
	raw, err := shareLinkOf(iran.Name, "127.0.0.2", saved)
	if err != nil {
		t.Fatal(err)
	}
	link, err := DecodeShareLink(raw)
	if err != nil {
		t.Fatal(err)
	}
	peer, err := kharejFromLink(link, LinkApplyOptions{Name: "standby-client"})
	if err != nil {
		t.Fatal(err)
	}
	peer.SkipOptz = true
	if err := validateFallbackSelection(peer); err != nil {
		t.Fatal(err)
	}
	if iran.KeepAlive != 75 || peer.KeepAlive != 75 || peer.RemoteAddr != proxy || peer.FallbackDwell != dwell || !slices.Equal(peer.FallbackTransports, []string{"wss"}) {
		t.Fatal("peer did not preserve standby settings")
	}
	sf, cf := filepath.Join(dir, "server.toml"), filepath.Join(dir, "client.toml")
	writeTestFile(t, sf, iran.Render())
	writeTestFile(t, cf, peer.Render())
	sl, cl := filepath.Join(dir, "server.log"), filepath.Join(dir, "client.log")
	startTestEngine(t, bin, sf, sl)
	time.Sleep(300 * time.Millisecond)
	startTestEngine(t, bin, cf, cl)
	t.Cleanup(func() {
		if t.Failed() {
			a, _ := os.ReadFile(sl)
			b, _ := os.ReadFile(cl)
			t.Logf("server: %s\nclient: %s", tail(a), tail(b))
		}
	})
	if err := awaitTestEcho(target, false, 25*time.Second); err != nil {
		t.Fatalf("primary: %v", err)
	}
	if udpPackets.Load() == 0 || tcpPaths.Load() != 0 {
		t.Fatal("primary did not exclusively use UDP")
	}
	t.Log("primary QUIC carried bytes; no standby TCP connection")
	// Quiet for longer than the shortened idle timeout. Wire keepalives must
	// hold the primary open and prevent a false failover on a healthy path.
	time.Sleep(35 * time.Second)
	if err := awaitTestEcho(target, false, 5*time.Second); err != nil {
		t.Fatalf("quiet primary: %v", err)
	}
	if tcpPaths.Load() != 0 {
		t.Fatal("healthy idle primary rotated to standby")
	}
	t.Log("healthy idle primary stayed up for 35s")
	if stress {
		standbyStressPath(t, target, "quic")
		if tcpPaths.Load() != 0 {
			t.Fatal("partial loss triggered premature standby rotation")
		}
	}
	blocked.Store(true)
	started := time.Now()
	if err := awaitTestEcho(target, false, 75*time.Second); err != nil {
		t.Fatalf("standby: %v", err)
	}
	if tcpPaths.Load() == 0 {
		t.Fatal("recovery did not use WSS TCP path")
	}
	t.Logf("same forwarded port recovered byte-exact traffic after %s", time.Since(started).Round(time.Millisecond))
	if stress {
		standbyStressPath(t, target, "wss")
	}
}

// Regression for the shared probe: a complete-length but corrupt reply is
// not a successful recovery even if neither read nor write returned an error.
func TestStandbyEchoRejectsCorruption(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(time.Second))
				buf := make([]byte, 32<<10)
				if _, err := io.ReadFull(c, buf); err != nil {
					return
				}
				buf[0] ^= 0xff
				_, _ = c.Write(buf)
			}()
		}
	}()
	if err := awaitTestEcho(l.Addr().String(), false, 100*time.Millisecond); err == nil {
		t.Fatal("accepted corrupt echo")
	}
}
