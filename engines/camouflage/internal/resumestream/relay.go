package resumestream

import (
	"io"
	"net"
	"time"

	"github.com/hashicorp/yamux"
)

// Relay preserves TCP half-close: finishing a request must not discard its reply.
func Relay(a, b net.Conn) {
	done := make(chan error, 2)
	copyHalf := func(dst, src net.Conn) {
		_, err := io.Copy(dst, src)
		if err == nil {
			switch c := dst.(type) {
			case interface{ CloseWrite() error }:
				err = c.CloseWrite()
			case *yamux.Stream:
				// Yamux v0.1.2 Close sends FIN and leaves the read half
				// available until the peer also closes.
				err = c.Close()
			default:
				err = io.ErrClosedPipe
			}
		}
		done <- err
	}
	go copyHalf(a, b)
	go copyHalf(b, a)
	abort := func() {
		// For a native Yamux stream Close is directional. Expire pending
		// I/O too so a failed direction cannot leave the other copy waiting.
		now := time.Now()
		_ = a.SetDeadline(now)
		_ = b.SetDeadline(now)
		a.Close()
		b.Close()
	}
	if err := <-done; err != nil {
		abort()
	}
	if err := <-done; err != nil {
		abort()
	}
	for _, conn := range []net.Conn{a, b} {
		if c, ok := conn.(*Conn); ok {
			c.finish()
		}
	}
}
func (c *Conn) finish() {
	c.CloseWrite()
	deadline := time.Now().Add(grace)
	for {
		c.mu.Lock()
		ready := c.closed || (len(c.tx) == 0 && c.finDelivered)
		ch := c.changed
		c.mu.Unlock()
		if ready {
			return
		}
		if wait(ch, deadline) != nil {
			return
		}
	}
}
