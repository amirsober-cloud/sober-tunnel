package ingress

import (
	"bytes"
	"net"
	"testing"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/internal/tunproto"
)

// Real UDP loopback socket and bidirectional tunnel framing, isolated from WAN.
func BenchmarkUDPAssociationEcho(b *testing.B) {
	relay, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		b.Fatal(err)
	}
	ctrlA, ctrlB := net.Pipe()
	streamA, streamB := net.Pipe()
	done := make(chan struct{})
	go func() { defer close(done); relayUDP(ctrlB, relay, streamA) }()
	b.Cleanup(func() {
		ctrlA.Close()
		ctrlB.Close()
		streamA.Close()
		streamB.Close()
		relay.Close()
		select {
		case <-done:
		case <-time.After(time.Second):
			b.Error("relay did not stop")
		}
	})
	client, err := net.DialUDP("udp4", nil, relay.LocalAddr().(*net.UDPAddr))
	if err != nil {
		b.Fatal(err)
	}
	defer client.Close()
	client.SetDeadline(time.Now().Add(time.Minute))
	streamB.SetDeadline(time.Now().Add(time.Minute))
	target := tunproto.Addr{IP: net.IPv4(192, 0, 2, 1), Port: 443}
	p := bytes.Repeat([]byte{42}, 1350)
	packet := tunproto.BuildSocksUDPHeader(target, p)
	reply := make([]byte, len(packet)+16)
	var rx, tx tunproto.DatagramBuffer
	b.SetBytes(int64(2 * len(p)))
	b.ReportAllocs()
	for b.Loop() {
		if _, err := client.Write(packet); err != nil {
			b.Fatal(err)
		}
		a, q, err := rx.Read(streamB)
		if err != nil || !bytes.Equal(p, q) {
			b.Fatal("request mismatch", err)
		}
		if err := tx.Write(streamB, a, q); err != nil {
			b.Fatal(err)
		}
		n, err := client.Read(reply)
		if err != nil || !bytes.Equal(reply[:n], packet) {
			b.Fatal("reply mismatch", err)
		}
	}
}

func TestUDPReplyReuseAfterJumbo(t *testing.T) {
	client, _, tunnel := newUDPRelayPair(t)
	sendUDPTestPacket(t, client, "ready")
	readTunnelTestPacket(t, tunnel, "ready")
	client.SetReadDeadline(time.Now().Add(time.Second))
	tunnel.SetWriteDeadline(time.Now().Add(time.Second))
	buf := make([]byte, 65507)
	target := regressionTarget
	for i, size := range []int{1350, 65000, 3, 8192, 0, 1400} {
		p := bytes.Repeat([]byte{byte(i + 1)}, size)
		if err := tunproto.WriteDatagram(tunnel, target, p); err != nil {
			t.Fatal(err)
		}
		n, err := client.Read(buf)
		if err != nil {
			t.Fatal(err)
		}
		if want := tunproto.BuildSocksUDPHeader(target, p); !bytes.Equal(buf[:n], want) {
			t.Fatalf("packet %d size %d mismatch", i, size)
		}
	}
}

// An invalid first datagram must not take ownership of the association.
func TestUDPInvalidDatagramDoesNotPinSender(t *testing.T) {
	client, stranger, tunnel := newUDPRelayPair(t)
	if _, err := stranger.Write([]byte{0, 0, 1, 1}); err != nil {
		t.Fatal(err)
	}
	tunnel.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
	if _, _, err := tunproto.ReadDatagram(tunnel); err == nil {
		t.Fatal("invalid datagram forwarded")
	} else if timeout, ok := err.(net.Error); !ok || !timeout.Timeout() {
		t.Fatalf("unexpected tunnel error: %v", err)
	}
	tunnel.SetReadDeadline(time.Time{})
	sendUDPTestPacket(t, client, "valid")
	readTunnelTestPacket(t, tunnel, "valid")
	if err := tunproto.WriteDatagram(tunnel, regressionTarget, []byte("reply")); err != nil {
		t.Fatal(err)
	}
	assertUDPReply(t, client, "reply")
}
