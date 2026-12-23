package egress

import (
	"bytes"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/internal/securestream"
	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/internal/tunproto"
)

// TestHandleUDPStreamRelay checks the egress relays a datagram to a target and
// returns the response, using a loopback echo server via the dialUDP seam.
func TestHandleUDPStreamRelay(t *testing.T) {
	echo, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		buf := make([]byte, 2048)
		for {
			n, src, err := echo.ReadFromUDP(buf)
			if err != nil {
				return
			}
			echo.WriteToUDP(buf[:n], src)
		}
	}()

	orig := dialUDP
	dialUDP = func(string) (*net.UDPConn, error) {
		return net.DialUDP("udp", nil, echo.LocalAddr().(*net.UDPAddr))
	}
	defer func() { dialUDP = orig }()

	hub, edge := net.Pipe()
	defer hub.Close()
	defer edge.Close()
	const key = "udp-relay-test-token"
	stopped := make(chan error, 1)
	go func() {
		defer edge.Close()
		stream, err := securestream.ServerHandshake(edge, edge, key, nil)
		if err == nil {
			handleUDPStream(stream)
		}
		stopped <- err
	}()
	streamHub, err := securestream.ClientHandshake(hub, hub, key)
	if err != nil {
		t.Fatal(err)
	}
	if err := streamHub.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	target := tunproto.Addr{IP: net.IPv4(192, 0, 2, 1), Port: 443}
	var tx, rx tunproto.DatagramBuffer
	for i := range 256 {
		size := []int{1200, 1350, 1400, 1452, 37}[i%5]
		want := bytes.Repeat([]byte{byte(i)}, size)
		if err := tx.Write(streamHub, target, want); err != nil {
			t.Fatal(err)
		}
		addr, payload, err := rx.Read(streamHub)
		if err != nil || addr.HostPort() != target.HostPort() || !bytes.Equal(payload, want) {
			t.Fatalf("datagram %d failed: %v", i, err)
		}
	}
	hub.Close()
	if err := <-stopped; err != nil {
		t.Fatal(err)
	}
}

// TestSafeDialUDPBlocksSSRF ensures UDP targets get the same SSRF gate as TCP.
func TestSafeDialUDPBlocksSSRF(t *testing.T) {
	for _, target := range []string{
		"127.0.0.1:53",
		"169.254.169.254:53", // cloud metadata over UDP
		"10.0.0.1:53",
		"192.168.1.1:53",
		"[::1]:53",
	} {
		if _, err := safeDialUDP(target); !errors.Is(err, errBlockedTarget) {
			t.Errorf("safeDialUDP(%q) err = %v, want errBlockedTarget", target, err)
		}
	}
}
