package ingress

import (
	"bytes"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/config"
	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/internal/pool"
	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/internal/tunproto"
	"github.com/hashicorp/yamux"
)

func requestSOCKSTCP(t *testing.T, c net.Conn) {
	t.Helper()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Write([]byte{5, 1, 0}); err != nil {
		t.Fatal(err)
	}
	var greet [2]byte
	if _, err := io.ReadFull(c, greet[:]); err != nil || greet != [2]byte{5, 0} {
		t.Fatalf("greeting %x %v", greet, err)
	}
	if _, err := c.Write([]byte{5, 1, 0, 1, 192, 0, 2, 1, 0, 80}); err != nil {
		t.Fatal(err)
	}
}

// A new request arrives before the existing pool refill has admitted its first
// authenticated pipe. It must not get a false success followed by a reset.
func TestSOCKSTCPWaitsForExistingRefill(t *testing.T) {
	hm := pool.NewHubManager()
	t.Cleanup(hm.Close)
	ready := make(chan struct{})
	var release sync.Once
	t.Cleanup(func() { release.Do(func() { close(ready) }) })
	hm.RegisterNode(config.ForeignNode{Alias: "test", AuthToken: "test-token", MinConnections: 1, MaxConnections: 1, BandwidthLimitMbps: pool.Unlimited}, func() (*yamux.Session, string, error) {
		<-ready
		a, b := net.Pipe()
		cfg := yamux.DefaultConfig()
		cfg.EnableKeepAlive = false
		srv, err := yamux.Server(b, cfg)
		if err != nil {
			a.Close()
			b.Close()
			return nil, "", err
		}
		cli, err := yamux.Client(a, cfg)
		if err != nil {
			srv.Close()
			a.Close()
			return nil, "", err
		}
		go func() {
			defer srv.Close()
			for {
				st, err := srv.AcceptStream()
				if err != nil {
					return
				}
				go func() {
					defer st.Close()
					kind, err := tunproto.ReadStreamType(st)
					if err != nil || kind != tunproto.StreamTCP {
						return
					}
					target, err := tunproto.ReadTCPTarget(st)
					if err != nil || target != "192.0.2.1:80" {
						return
					}
					data := make([]byte, 4)
					if _, err = io.ReadFull(st, data); err == nil {
						st.Write(data)
					}
				}()
			}
		}()
		return cli, "ssh", nil
	})
	client, local := net.Pipe()
	defer client.Close()
	defer local.Close()
	done := make(chan struct{})
	go func() { defer close(done); handleClientTraffic(local, "test", hm) }()
	requestSOCKSTCP(t, client)
	client.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	var single [1]byte
	if n, err := client.Read(single[:]); n != 0 || err == nil {
		t.Fatalf("reply before stream admitted: %x %v", single[:n], err)
	} else if ne, ok := err.(net.Error); !ok || !ne.Timeout() {
		t.Fatalf("connection failed while refilling: %v", err)
	}
	client.SetDeadline(time.Now().Add(4 * time.Second))
	release.Do(func() { close(ready) })
	var reply [10]byte
	if _, err := io.ReadFull(client, reply[:]); err != nil || reply[0] != 5 || reply[1] != repSuccess {
		t.Fatalf("reply after refill: %x %v", reply, err)
	}
	want := []byte("ping")
	if _, err := client.Write(want); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len(want))
	if _, err := io.ReadFull(client, got); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("data after refill: %q %v", got, err)
	}
	client.Close()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("relay failed to stop")
	}
}

func TestSOCKSTCPMissingPoolReturnsFailure(t *testing.T) {
	hm := pool.NewHubManager()
	defer hm.Close()
	client, local := net.Pipe()
	defer client.Close()
	go handleClientTraffic(local, "missing", hm)
	requestSOCKSTCP(t, client)
	var reply [10]byte
	if _, err := io.ReadFull(client, reply[:]); err != nil || reply[0] != 5 || reply[1] != repGeneralFailure {
		t.Fatalf("expected SOCKS failure, got %x %v", reply, err)
	}
}

func TestSOCKSUDPMissingPoolReturnsFailure(t *testing.T) {
	hm := pool.NewHubManager()
	defer hm.Close()
	client, local := net.Pipe()
	defer client.Close()
	go handleClientTraffic(local, "missing", hm)
	client.SetDeadline(time.Now().Add(time.Second))
	if _, err := client.Write([]byte{5, 1, 0}); err != nil {
		t.Fatal(err)
	}
	var greet [2]byte
	if _, err := io.ReadFull(client, greet[:]); err != nil || greet != [2]byte{5, 0} {
		t.Fatalf("greeting %x %v", greet, err)
	}
	if _, err := client.Write([]byte{5, 3, 0, 1, 0, 0, 0, 0, 0, 0}); err != nil {
		t.Fatal(err)
	}
	var reply [10]byte
	if _, err := io.ReadFull(client, reply[:]); err != nil || reply[0] != 5 || reply[1] != repGeneralFailure {
		t.Fatalf("expected SOCKS UDP failure, got %x %v", reply, err)
	}
}

func TestSOCKSUDPReadyStreamCarriesFirstDatagram(t *testing.T) {
	hm := pool.NewHubManager()
	defer hm.Close()
	hm.RegisterNode(config.ForeignNode{Alias: "udp", AuthToken: "test-token", MinConnections: 1, MaxConnections: 1, BandwidthLimitMbps: pool.Unlimited}, func() (*yamux.Session, string, error) {
		a, b := net.Pipe()
		cfg := yamux.DefaultConfig()
		cfg.EnableKeepAlive = false
		srv, err := yamux.Server(b, cfg)
		if err != nil {
			a.Close()
			b.Close()
			return nil, "", err
		}
		cli, err := yamux.Client(a, cfg)
		if err != nil {
			a.Close()
			srv.Close()
			return nil, "", err
		}
		go func() {
			defer srv.Close()
			for {
				st, err := srv.AcceptStream()
				if err != nil {
					return
				}
				go func() {
					defer st.Close()
					kind, err := tunproto.ReadStreamType(st)
					if err != nil || kind != tunproto.StreamUDP {
						return
					}
					addr, body, err := tunproto.ReadDatagram(st)
					if err == nil {
						_ = tunproto.WriteDatagram(st, addr, body)
					}
				}()
			}
		}()
		return cli, "ssh", nil
	})
	// Wait for both normal sub-pools. Do not alter their admission timing.
	deadline := time.Now().Add(5 * time.Second)
	for hm.GetStats("udp").ActiveConns < 3 {
		if time.Now().After(deadline) {
			t.Fatal("pool did not warm")
		}
		time.Sleep(5 * time.Millisecond)
	}
	ctrl, local := net.Pipe()
	defer ctrl.Close()
	done := make(chan struct{})
	go func() { defer close(done); handleClientTraffic(local, "udp", hm) }()
	ctrl.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := ctrl.Write([]byte{5, 1, 0}); err != nil {
		t.Fatal(err)
	}
	var greet [2]byte
	if _, err := io.ReadFull(ctrl, greet[:]); err != nil || greet != [2]byte{5, 0} {
		t.Fatalf("greeting %x %v", greet, err)
	}
	if _, err := ctrl.Write([]byte{5, 3, 0, 1, 0, 0, 0, 0, 0, 0}); err != nil {
		t.Fatal(err)
	}
	var reply [10]byte
	if _, err := io.ReadFull(ctrl, reply[:]); err != nil || reply[0] != 5 || reply[1] != repSuccess {
		t.Fatalf("SOCKS UDP setup: %x %v", reply, err)
	}
	c, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IP(reply[4:8]), Port: int(reply[8])<<8 | int(reply[9])})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(time.Second))
	want := tunproto.BuildSocksUDPHeader(tunproto.Addr{IP: net.IPv4(192, 0, 2, 1), Port: 443}, []byte("first datagram"))
	if _, err := c.Write(want); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, 128)
	n, err := c.Read(got)
	if err != nil || !bytes.Equal(got[:n], want) {
		t.Fatalf("first reply %x %v", got[:n], err)
	}
	ctrl.Close()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("UDP relay did not stop")
	}
}
