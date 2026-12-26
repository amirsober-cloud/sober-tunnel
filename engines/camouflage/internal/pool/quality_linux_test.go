package pool

import (
	"io"
	"net"
	"testing"
	"time"
)

func TestTCPQualityLinuxSocket(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	c, err := net.DialTimeout("tcp4", l.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	peer, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	peer.SetReadDeadline(time.Now().Add(3 * time.Second))
	read := tcpReader(c.(*net.TCPConn))
	if read == nil {
		t.Fatal("missing TCP reader")
	}
	start, ok := read()
	if !ok {
		t.Fatal("TCP_INFO unavailable")
	}
	if _, err := c.Write([]byte("test")); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(peer, make([]byte, 4)); err != nil {
		t.Fatal(err)
	}
	end, ok := read()
	if !ok || end.sent <= start.sent {
		t.Fatal("missing outbound segments")
	}
	c.Close()
	if _, ok := read(); ok {
		t.Fatal("closed socket readable")
	}
}
