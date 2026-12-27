package e2e

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/config"
)

func TestQUICToWSSRecovery(t *testing.T) {
	for _, dwell := range []int{0, 10} {
		t.Run(fmt.Sprintf("dwell_%s", config.Dwell(dwell)), func(t *testing.T) {
			backend := startEchoBackend(t)
			tunnelPort, entryPort := freePort(t), freePort(t)
			upstream := fmt.Sprintf("127.0.0.1:%d", tunnelPort)
			udp, listener := pairedRecoveryRelay(t, upstream)
			tcpConnections := forwardRecoveryTCP(t, listener, upstream)

			const token = "quic-wss-recovery-token-0123456789"
			srv := baseServerConfig("quic", tunnelPort, entryPort, backend.addr, token)
			srv.TLSCertFile, srv.TLSKeyFile = testCert(t)
			cli := baseClientConfig("quic", udp.Addr, token, nil)
			srv.FallbackTransports = []config.TransportType{config.WSS}
			cli.FallbackTransports = []config.TransportType{config.WSS}
			srv.FallbackDwell, cli.FallbackDwell = dwell, dwell

			started := time.Now()
			tun := runPair(t, srv, cli, entryPort, tunnelPort)
			if err := tun.waitReady(tunnelReadyTimeout); err != nil {
				t.Fatalf("clean QUIC path: %v", err)
			}
			if tcpConnections.Load() != 0 {
				t.Fatal("clean path unexpectedly used TCP")
			}
			t.Logf("clean startup: %s", time.Since(started).Round(time.Millisecond))

			payload := randomPayload(t, 64*1024)
			udp.SetLoss(20)
			dropped := udp.dropped.Load()
			started = time.Now()
			if err := tun.roundTrip(payload); err != nil {
				t.Fatalf("QUIC round trip with 20%% configured loss: %v", err)
			}
			if tcpConnections.Load() != 0 || udp.dropped.Load() == dropped {
				t.Fatal("the transfer must exercise packet loss on QUIC")
			}
			t.Logf("64 KiB round trip with 20%% configured loss: %s", time.Since(started).Round(time.Millisecond))

			udp.SetLoss(100)
			started = time.Now()
			if err := tun.waitReady(3*config.Dwell(dwell) + 30*time.Second); err != nil {
				t.Fatalf("WSS recovery after %s: %v", time.Since(started), err)
			}
			recovery := time.Since(started)
			if tcpConnections.Load() == 0 {
				t.Fatal("recovery did not use the TCP path")
			}
			if err := tun.roundTrip(payload); err != nil {
				t.Fatalf("64 KiB did not survive WSS failover: %v", err)
			}
			t.Logf("first successful round trip after total UDP loss: %s", recovery.Round(time.Millisecond))
		})
	}
}

// The relay keeps one client address for both transports while letting the test
// drop only UDP. TCP remains transparent to the TLS session.
func pairedRecoveryRelay(t *testing.T, upstream string) (*lossyRelay, net.Listener) {
	t.Helper()
	// UDP ephemeral allocation does not reserve the matching TCP port.
	for range 32 {
		r := startLossyRelay(t, upstream, 0)
		listener, err := net.Listen("tcp", r.Addr)
		if err == nil {
			return r, listener
		}
		r.Stop()
		if !errors.Is(err, syscall.EADDRINUSE) {
			t.Fatal(err)
		}
	}
	t.Fatal("no free TCP/UDP pair after 32 attempts")
	return nil, nil
}
func forwardRecoveryTCP(t *testing.T, listener net.Listener, upstream string) *atomic.Int64 {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	var accepted atomic.Int64
	var workers sync.WaitGroup
	workers.Go(func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			workers.Go(func() {
				defer client.Close()
				stop := context.AfterFunc(ctx, func() { client.Close() })
				defer stop()
				server, err := net.DialTimeout("tcp", upstream, time.Second)
				if err != nil {
					return
				}
				defer server.Close()
				done := make(chan struct{})
				go func() {
					defer close(done)
					io.Copy(server, client)
					server.Close()
				}()
				io.Copy(client, server)
				client.Close()
				<-done
			})
		}
	})
	t.Cleanup(func() {
		cancel()
		listener.Close()
		workers.Wait()
	})
	return &accepted
}
