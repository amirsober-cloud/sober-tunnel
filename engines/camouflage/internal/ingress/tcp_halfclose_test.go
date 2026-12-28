package ingress

import (
	"io"
	"net"
	"testing"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/config"
	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/internal/pool"
	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/internal/tunproto"
	"github.com/hashicorp/yamux"
)

func TestOrdinaryTCPRelayPreservesReplyAfterClientFIN(t *testing.T) {
	hm := pool.NewHubManager()
	t.Cleanup(hm.Close)
	hm.RegisterNode(config.ForeignNode{Alias: "test", AuthToken: "test-token", MinConnections: 1, MaxConnections: 1, BandwidthLimitMbps: pool.Unlimited},
		func() (*yamux.Session, string, error) {
			a, b := net.Pipe()
			srv, err := yamux.Server(a, yamux.DefaultConfig())
			if err != nil {
				a.Close()
				b.Close()
				return nil, "", err
			}
			cli, err := yamux.Client(b, yamux.DefaultConfig())
			if err != nil {
				srv.Close()
				b.Close()
				return nil, "", err
			}
			go func() {
				defer srv.Close()
				st, err := srv.AcceptStream()
				if err != nil {
					return
				}
				defer st.Close()
				if kind, err := tunproto.ReadStreamType(st); err != nil || kind != tunproto.StreamTCP {
					return
				}
				if _, err := tunproto.ReadTCPTarget(st); err != nil {
					return
				}
				body, err := io.ReadAll(st)
				if err != nil || string(body) != "request" {
					return
				}
				// Backend requires EOF before producing a response.
				time.Sleep(20 * time.Millisecond)
				st.Write([]byte("response"))
			}()
			return cli, "ssh", nil
		})
	deadline := time.Now().Add(3 * time.Second)
	for hm.GetStats("test").ActiveConns < 3 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if hm.GetStats("test").ActiveConns < 3 {
		t.Fatal("pool warmup timed out")
	}
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	client, err := net.DialTCP("tcp4", nil, ln.Addr().(*net.TCPAddr))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	relay, err := ln.AcceptTCP()
	if err != nil {
		t.Fatal(err)
	}
	defer relay.Close()
	done := make(chan struct{})
	go func() { defer close(done); defer relay.Close(); handleTCPConnect(relay, "example.com:80", "test", hm) }()
	client.SetReadDeadline(time.Now().Add(time.Second))
	var reply [10]byte
	if _, err := io.ReadFull(client, reply[:]); err != nil || reply[0] != 5 || reply[1] != repSuccess {
		t.Fatalf("SOCKS reply: %x, %v", reply, err)
	}
	if _, err := client.Write([]byte("request")); err != nil {
		t.Fatal(err)
	}
	if err := client.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	client.SetReadDeadline(time.Now().Add(2 * time.Second))
	got, err := io.ReadAll(client)
	if err != nil || string(got) != "response" {
		t.Fatalf("reply after FIN: %q, %v", got, err)
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("relay did not finish")
	}
}
