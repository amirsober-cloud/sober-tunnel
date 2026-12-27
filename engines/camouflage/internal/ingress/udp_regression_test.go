package ingress

import (
	"errors"
	"net"
	"testing"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/internal/tunproto"
)

func newUDPRelayPair(t *testing.T) (legitimate, stranger *net.UDPConn, tunnel net.Conn) {
	t.Helper()
	relay, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { relay.Close() })
	ctrlA, ctrlB := net.Pipe()
	streamHub, streamEgress := net.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer streamHub.Close()
		defer ctrlB.Close()
		relayUDP(ctrlB, relay, streamHub)
	}()
	t.Cleanup(func() {
		ctrlA.Close()
		ctrlB.Close()
		streamHub.Close()
		streamEgress.Close()
		relay.Close()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("relay did not stop")
		}
	})
	dial := func() *net.UDPConn {
		c, err := net.DialUDP("udp4", nil, relay.LocalAddr().(*net.UDPAddr))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	return dial(), dial(), streamEgress
}

var regressionTarget = tunproto.Addr{IP: net.IPv4(8, 8, 8, 8), Port: 53}

func sendUDPTestPacket(t *testing.T, c *net.UDPConn, payload string) {
	t.Helper()
	if _, err := c.Write(tunproto.BuildSocksUDPHeader(regressionTarget, []byte(payload))); err != nil {
		t.Fatal(err)
	}
}
func readTunnelTestPacket(t *testing.T, c net.Conn, want string) {
	t.Helper()
	c.SetReadDeadline(time.Now().Add(time.Second))
	_, got, err := tunproto.ReadDatagram(c)
	if err != nil || string(got) != want {
		t.Fatalf("tunnel got %q, %v; want %q", got, err, want)
	}
	c.SetReadDeadline(time.Time{})
}
func assertUDPReply(t *testing.T, c *net.UDPConn, want string) {
	t.Helper()
	c.SetReadDeadline(time.Now().Add(time.Second))
	b := make([]byte, 128)
	n, err := c.Read(b)
	if err != nil {
		t.Fatal(err)
	}
	_, off, err := tunproto.ParseSocksUDPHeader(b[:n])
	if err != nil || string(b[off:n]) != want {
		t.Fatalf("UDP reply %x, %v; want %q", b[:n], err, want)
	}
}

func TestRelayUDPRejectsOtherSender(t *testing.T) {
	client, stranger, tunnel := newUDPRelayPair(t)
	sendUDPTestPacket(t, client, "initial")
	readTunnelTestPacket(t, tunnel, "initial")
	sendUDPTestPacket(t, stranger, "intruder")
	tunnel.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	_, got, err := tunproto.ReadDatagram(tunnel)
	var timeout net.Error
	if !errors.As(err, &timeout) || !timeout.Timeout() {
		t.Fatalf("foreign datagram forwarded: %q, %v", got, err)
	}
	tunnel.SetReadDeadline(time.Time{})
	// Deliver a legitimate datagram afterwards. Only this datagram should arrive.
	sendUDPTestPacket(t, client, "second")
	readTunnelTestPacket(t, tunnel, "second")
	if err := tunproto.WriteDatagram(tunnel, regressionTarget, []byte("answer")); err != nil {
		t.Fatal(err)
	}
	assertUDPReply(t, client, "answer")
	stranger.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
	_, err = stranger.Read(make([]byte, 128))
	var nerr net.Error
	if !errors.As(err, &nerr) || !nerr.Timeout() {
		t.Fatalf("foreign client received a reply or unexpected error: %v", err)
	}
}

func TestRelayUDPOversizeReplyDoesNotEndAssociation(t *testing.T) {
	client, _, tunnel := newUDPRelayPair(t)
	sendUDPTestPacket(t, client, "request")
	readTunnelTestPacket(t, tunnel, "request")
	// Full-sized IPv4 UDP payload is legal on the egress but SOCKS overhead
	// makes its representation too big for the local IPv4 UDP socket.
	tunnel.SetWriteDeadline(time.Now().Add(time.Second))
	if err := tunproto.WriteDatagram(tunnel, regressionTarget, make([]byte, 65507)); err != nil {
		t.Fatal(err)
	}
	if err := tunproto.WriteDatagram(tunnel, regressionTarget, []byte("small")); err != nil {
		t.Fatalf("oversized reply closed association: %v", err)
	}
	assertUDPReply(t, client, "small")
}
