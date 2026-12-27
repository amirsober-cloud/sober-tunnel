package core

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/web"
	"github.com/sirupsen/logrus"
)

// tcpPair is two ends of one loopback TCP connection.
func tcpPair(t *testing.T) (*net.TCPConn, *net.TCPConn) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	dialed := make(chan net.Conn, 1)
	go func() {
		c, _ := net.Dial("tcp", ln.Addr().String())
		dialed <- c
	}()
	accepted, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	c := <-dialed
	deadline := time.Now().Add(5 * time.Second)
	accepted.SetDeadline(deadline)
	c.SetDeadline(deadline)
	t.Cleanup(func() { accepted.Close(); c.Close() })
	return accepted.(*net.TCPConn), c.(*net.TCPConn)
}

func runRelay(from, to net.Conn) <-chan struct{} {
	logger := logrus.New()
	logger.SetOutput(io.Discard)
	done := make(chan struct{})
	go func() {
		defer close(done)
		TCPConnectionHandler(context.Background(), false, from, to, logger, &web.Usage{}, 0, false)
	}()
	return done
}

// A client that sends its request and shuts its writing side still gets the
// reply, whichever side of the relay it is on.
func TestARelayPassesOnAHalfClose(t *testing.T) {
	for _, reversed := range []bool{false, true} {
		userSide, user := tcpPair(t)
		serviceSide, service := tcpPair(t)
		from, to := net.Conn(userSide), net.Conn(serviceSide)
		if reversed {
			from, to = to, from
		}
		done := runRelay(from, to)

		user.Write([]byte("request"))
		user.CloseWrite()
		got, err := io.ReadAll(service)
		if err != nil || string(got) != "request" {
			t.Fatalf("reversed=%v: the service got %q, %v", reversed, got, err)
		}
		if _, err := service.Write([]byte("reply")); err != nil {
			t.Fatalf("reversed=%v: %v", reversed, err)
		}
		service.CloseWrite()
		if got, err = io.ReadAll(user); err != nil || string(got) != "reply" {
			t.Fatalf("reversed=%v: the user got %q, %v", reversed, got, err)
		}
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatalf("reversed=%v: the relay did not end with both directions finished", reversed)
		}
		if _, err := userSide.Write([]byte("x")); err == nil {
			t.Fatalf("reversed=%v: the relay left its socket open", reversed)
		}
	}
}

// lastReadConn returns its data and the end of the stream from one Read, as a
// TLS connection does.
type lastReadConn struct {
	net.Conn
	data string
}

func (c *lastReadConn) Read(p []byte) (int, error) { return copy(p, c.data), io.EOF }

func TestARelayKeepsBytesThatArriveWithTheEndOfTheStream(t *testing.T) {
	near, far := net.Pipe()
	defer far.Close()
	source, unused := net.Pipe()
	defer unused.Close()
	done := runRelay(&lastReadConn{Conn: source, data: "the last bytes"}, near)

	far.SetDeadline(time.Now().Add(3 * time.Second))
	got, _ := io.ReadAll(far)
	if string(got) != "the last bytes" {
		t.Fatalf("got %q", got)
	}
	<-done
}
