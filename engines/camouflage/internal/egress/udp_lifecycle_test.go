package egress

import (
	"bytes"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/internal/tunproto"
)

type blockedFirstReply struct {
	net.Conn
	once    sync.Once
	entered chan struct{}
	release chan struct{}
}

func (s *blockedFirstReply) Write(p []byte) (int, error) {
	s.once.Do(func() { close(s.entered); <-s.release })
	return len(p), nil
}
func TestStaleReaderDoesNotCloseNewFlow(t *testing.T) {
	echo, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	recv := make(chan struct{}, 2)
	go func() {
		buf := make([]byte, 128)
		for i := 0; i < 2; i++ {
			n, a, e := echo.ReadFromUDP(buf)
			if e != nil {
				return
			}
			if i == 0 {
				echo.WriteToUDP(buf[:n], a)
			}
			recv <- struct{}{}
		}
	}()
	orig := dialUDP
	sockets := make(chan *net.UDPConn, 2)
	dialUDP = func(string) (*net.UDPConn, error) {
		c, e := net.DialUDP("udp", nil, echo.LocalAddr().(*net.UDPAddr))
		if e == nil {
			sockets <- c
		}
		return c, e
	}
	defer func() { dialUDP = orig }()
	hub, edge := net.Pipe()
	defer hub.Close()
	defer edge.Close()
	w := &blockedFirstReply{Conn: edge, entered: make(chan struct{}), release: make(chan struct{})}
	defer func() {
		select {
		case <-w.release:
		default:
			close(w.release)
		}
	}()
	stopped := make(chan struct{})
	go func() { handleUDPStreamWithIdleTimeout(w, 300*time.Millisecond); close(stopped) }()
	defer func() { hub.Close(); <-stopped }()
	hub.SetDeadline(time.Now().Add(4 * time.Second))
	target := tunproto.Addr{IP: net.IPv4(192, 0, 2, 1), Port: 443}
	if e := tunproto.WriteDatagram(hub, target, []byte("first")); e != nil {
		t.Fatal(e)
	}
	old := <-sockets
	<-recv
	select {
	case <-w.entered:
	case <-time.After(time.Second):
		t.Fatal("first reply did not block")
	}
	cutoff := time.Now().Add(2 * time.Second)
	for old.SetReadDeadline(time.Now().Add(time.Second)) == nil {
		if time.Now().After(cutoff) {
			t.Fatal("old flow did not expire")
		}
		time.Sleep(time.Millisecond)
	}
	if e := tunproto.WriteDatagram(hub, target, []byte("second")); e != nil {
		t.Fatal(e)
	}
	newer := <-sockets
	<-recv
	close(w.release)
	cutoff = time.Now().Add(100 * time.Millisecond)
	for time.Now().Before(cutoff) {
		if err := newer.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
			t.Fatalf("old reader closed new socket early: %v", err)
		}
		time.Sleep(time.Millisecond)
	}
}

// Many flow readers can be waiting on the same stream writer. Their frames
// must stay distinct when sharing the association's reusable send buffer.
func TestSharedDatagramBufferAcrossFlows(t *testing.T) {
	echo, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		buf := make([]byte, udpReadBufSize)
		for {
			n, a, err := echo.ReadFromUDP(buf)
			if err != nil {
				return
			}
			if _, err = echo.WriteToUDP(buf[:n], a); err != nil {
				return
			}
		}
	}()
	orig := dialUDP
	dialUDP = func(string) (*net.UDPConn, error) { return net.DialUDP("udp", nil, echo.LocalAddr().(*net.UDPAddr)) }
	defer func() { dialUDP = orig }()
	hub, edge := net.Pipe()
	defer edge.Close()
	done := make(chan struct{})
	go func() { handleUDPStream(edge); close(done) }()
	defer func() { hub.Close(); <-done }()
	hub.SetDeadline(time.Now().Add(5 * time.Second))
	const count = 32
	want := make(map[string][]byte, count)
	for i := 0; i < count; i++ {
		addr := tunproto.Addr{IP: net.IPv4(192, 0, 2, byte(i+1)), Port: 443}
		p := make([]byte, 1500+73*i)
		for j := range p {
			p[j] = byte(i + 1)
		}
		want[addr.HostPort()] = p
		if err := tunproto.WriteDatagram(hub, addr, p); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < count; i++ {
		addr, p, err := tunproto.ReadDatagram(hub)
		if err != nil {
			t.Fatal(err)
		}
		key := addr.HostPort()
		if expected, ok := want[key]; !ok || !bytes.Equal(expected, p) {
			t.Fatalf("incorrect response for %s", key)
		}
		delete(want, key)
	}
	if len(want) != 0 {
		t.Fatal("missing response")
	}
}
