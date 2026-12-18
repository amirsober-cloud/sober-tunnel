package egress

import (
	"io"
	"net"
	"testing"
	"time"
)

func TestSlotsRejectAndRecover(t *testing.T) {
	s := make(slots, 1)
	a, b := net.Pipe()
	defer b.Close()
	s.start(a, func(c net.Conn) { defer c.Close(); io.Copy(io.Discard, c) })
	x, y := net.Pipe()
	defer y.Close()
	s.start(x, func(c net.Conn) { c.Close(); t.Error("exceeded capacity") })
	y.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := y.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("expected immediate close, got %v", err)
	}
	if _, err := b.Write([]byte("still active")); err != nil {
		t.Fatal(err)
	}
	b.Close()
	select {
	case s <- struct{}{}:
		<-s
	case <-time.After(time.Second):
		t.Fatal("slot leaked")
	}
}
