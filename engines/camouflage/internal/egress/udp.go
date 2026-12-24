package egress

import (
	"errors"
	"log/slog"
	"net"
	"sync"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/internal/tunproto"
)

const (
	udpIdleTimeout = 60 * time.Second // close a UDP flow after this much silence
	udpMaxFlows    = 256              // per-stream NAT table cap (FD/memory guard)
	udpReadBufSize = 64 * 1024
)

// dialUDP is the seam used to open a vetted UDP socket to a target; overridable
// in tests to reach a loopback echo server without tripping the SSRF gate.
var dialUDP = safeDialUDP

// udpFlow is one connected UDP socket to a single target, with an idle timer.
type udpFlow struct {
	conn       *net.UDPConn
	target     tunproto.Addr // echoed back as the source of responses
	timer      *time.Timer
	mu         sync.Mutex // timer and lifecycle state, independent of other destinations
	lastActive time.Time
	closed     bool
}

// handleUDPStream relays a UDP association's datagrams to the internet. It keeps a
// per-stream NAT table of connected UDP sockets (one per target) with idle
// timeouts, bounds the table size, and applies the same SSRF gate as TCP to every
// target. Responses are written back on the stream as tunproto datagrams.
func handleUDPStream(stream net.Conn) {
	handleUDPStreamWithIdleTimeout(stream, udpIdleTimeout)
}

func handleUDPStreamWithIdleTimeout(stream net.Conn, idleTimeout time.Duration) {
	var mu sync.Mutex
	flows := make(map[string]*udpFlow)
	var streamWriteMu sync.Mutex // multiple flow readers write back to one stream

	// Scratch belongs to the association, not each flow. The write mutex
	// serializes both framing and sending, so no response retains the buffer.
	var tx tunproto.DatagramBuffer

	// Caller holds both association and flow locks, in that order.
	retireLocked := func(key string, f *udpFlow) {
		delete(flows, key)
		f.closed = true
		f.timer.Stop()
		f.conn.Close()
	}
	closeLocked := func(key string, expected *udpFlow) {
		if flows[key] != expected {
			return // a timer or reader from a retired flow must not close its successor
		}
		expected.mu.Lock()
		defer expected.mu.Unlock()
		retireLocked(key, expected)
	}
	closeFlow := func(key string, expected *udpFlow) {
		mu.Lock()
		defer mu.Unlock()
		closeLocked(key, expected)
	}
	// Response traffic must not contend with DNS or dialing other flows
	// under the association lock. This takes only the flow lock.
	touchFlow := func(f *udpFlow) bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.closed {
			return false
		}
		f.lastActive = time.Now()
		f.timer.Reset(idleTimeout)
		return true
	}
	expireFlow := func(key string, expected *udpFlow) {
		mu.Lock()
		defer mu.Unlock()
		if flows[key] != expected {
			return
		}
		expected.mu.Lock()
		defer expected.mu.Unlock()
		// AfterFunc can already be running when Reset is called. Recheck
		// last activity before permitting that callback to retire a live flow.
		if remaining := idleTimeout - time.Since(expected.lastActive); remaining > 0 {
			expected.timer.Reset(remaining)
			return
		}
		retireLocked(key, expected)
	}

	defer func() {
		mu.Lock()
		for key, f := range flows {
			closeLocked(key, f)
		}
		mu.Unlock()
	}()

	var rx tunproto.DatagramBuffer
	for {
		addr, payload, err := rx.Read(stream)
		if err != nil {
			return
		}
		key := addr.HostPort()

		mu.Lock()
		f, ok := flows[key]
		if !ok {
			if len(flows) >= udpMaxFlows {
				mu.Unlock()
				continue // table full: drop
			}
			uconn, derr := dialUDP(key)
			if derr != nil {
				mu.Unlock()
				if errors.Is(derr, errBlockedTarget) {
					slog.Warn("blocked SSRF attempt (UDP)", "target", key)
				}
				continue
			}
			f = &udpFlow{conn: uconn, target: addr, lastActive: time.Now()}
			created := f // callback captures the identity, not a mutable map entry
			f.timer = time.AfterFunc(idleTimeout, func() { expireFlow(key, created) })
			flows[key] = f
			go udpResponseReader(f, key, stream, &streamWriteMu, &tx, touchFlow, closeFlow)
		} else {
			touchFlow(f)
		}
		mu.Unlock()
		if _, werr := f.conn.Write(payload); werr != nil {
			closeFlow(key, f)
		}
	}
}

// udpResponseReader reads datagrams coming back from the target and writes them to
// the tunnel stream (source = the target address), until the socket closes.
func udpResponseReader(f *udpFlow, key string, stream net.Conn, streamWriteMu *sync.Mutex, tx *tunproto.DatagramBuffer, touchFlow func(*udpFlow) bool, closeFlow func(string, *udpFlow)) {
	defer closeFlow(key, f)
	buf := make([]byte, udpReadBufSize)
	for {
		n, err := f.conn.Read(buf)
		if err != nil {
			return
		}
		if !touchFlow(f) {
			return
		}
		streamWriteMu.Lock()
		werr := tx.Write(stream, f.target, buf[:n])
		streamWriteMu.Unlock()
		if werr != nil {
			return
		}
	}
}
