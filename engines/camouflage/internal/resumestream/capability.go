package resumestream

import (
	"io"
	"net"
	"sync"
	"time"
)

// Capability caches an egress's supported window for one node. The probe never
// opens a backend connection. Older egresses close the unknown stream.
type Capability struct {
	mu    sync.Mutex
	until time.Time
	large bool
}

func (c *Capability) Dial(opener OpenFunc) (net.Conn, error) {
	large, err := c.supportsLargeWindow(opener)
	if err != nil {
		return nil, err
	}
	return dial(opener, large)
}

func (c *Capability) supportsLargeWindow(opener OpenFunc) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Now().Before(c.until) {
		return c.large, nil
	}
	wire, err := opener()
	if err != nil {
		return false, err
	}
	defer wire.Close()
	_ = wire.SetDeadline(time.Now().Add(time.Second))
	var reply [1]byte
	c.large = false
	if writeAll(wire, []byte{CapabilityType}) == nil {
		_, err := io.ReadFull(wire, reply[:])
		c.large = err == nil && reply[0] == largeVersion
	}
	c.until = time.Now().Add(time.Minute)
	return c.large, nil
}

// ReplyCapability answers on an authenticated stream without allocating registry state.
func ReplyCapability(wire net.Conn) {
	_ = wire.SetWriteDeadline(time.Now().Add(time.Second))
	_ = writeAll(wire, []byte{largeVersion})
}
