package ingress

import (
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/internal/pool"
	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/internal/tunproto"
)

const (
	udpBufSize      = 64 * 1024 // max datagram we read from the local SOCKS client
	udpQueueDepth   = 256       // bounded outbound queue; drop when full (UDP tolerates loss)
	maxUDPv4Payload = 65507     // IPv4 UDP socket payload, excluding IP and UDP headers
)

// handleUDPAssociate implements SOCKS5 UDP ASSOCIATE. It opens a localhost relay
// UDP socket, tells the client where to send its datagrams, opens ONE UDP tunnel
// stream to the egress, and relays datagrams both ways until the control TCP
// connection closes (RFC 1928: the association lives with its control conn).
//
// Backpressure policy: the client->tunnel path uses a bounded queue and drops
// datagrams when the tunnel is congested, so a slow link never stalls the read
// loop or grows memory unboundedly.
func handleUDPAssociate(ctrlConn net.Conn, nodeAlias string, hubManager *pool.HubManager) {
	// 1. Relay UDP socket on loopback (same host as Xray; same model in a future
	// client package).
	relay, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		_ = sendSocksReply(ctrlConn, repGeneralFailure, net.IPv4zero, 0)
		return
	}
	defer relay.Close()

	// A UDP association must have a tunnel stream before advertising a local
	// relay address. Otherwise the application gets success and loses its
	// first datagrams immediately. Keep UDP admission fail-fast, not queued.
	fail := func() {
		_ = ctrlConn.SetWriteDeadline(time.Now().Add(handshakeTimeout))
		_ = sendSocksReply(ctrlConn, repGeneralFailure, net.IPv4zero, 0)
	}
	stream, err := hubManager.GetStreamUDP(nodeAlias)
	if err != nil {
		fail()
		return
	}
	defer stream.Close()
	if err := tunproto.WriteUDPHeader(stream); err != nil {
		fail()
		return
	}

	localPort := uint16(relay.LocalAddr().(*net.UDPAddr).Port)
	_ = ctrlConn.SetWriteDeadline(time.Now().Add(handshakeTimeout))
	if err := sendSocksReply(ctrlConn, repSuccess, net.IPv4(127, 0, 0, 1), localPort); err != nil {
		return
	}
	_ = ctrlConn.SetDeadline(time.Time{}) // control conn stays open for association lifetime

	// 3. Relay datagrams both ways until teardown.
	relayUDP(ctrlConn, relay, stream)
}

// relayUDP pumps datagrams between the local relay UDP socket and the UDP tunnel
// stream, tearing down when the control conn or the stream closes. Extracted for
// testability (the tunnel stream can be any net.Conn).
func relayUDP(ctrlConn net.Conn, relay *net.UDPConn, stream net.Conn) {
	var clientAddr atomic.Pointer[net.UDPAddr] // learned from the first datagram
	done := make(chan struct{})
	var once sync.Once
	closeAll := func() { once.Do(func() { close(done) }) }

	type dgram struct {
		addr tunproto.Addr
		data []byte
	}
	sendCh := make(chan dgram, udpQueueDepth)

	// Writer: drains the queue to the tunnel stream (single writer -> no stream mutex).
	go func() {
		defer closeAll()
		var tx tunproto.DatagramBuffer
		for {
			select {
			case <-done:
				return
			case d := <-sendCh:
				if err := tx.Write(stream, d.addr, d.data); err != nil {
					return
				}
			}
		}
	}()

	// A. Client -> tunnel (drop-on-congestion).
	go func() {
		defer closeAll()
		reporter, _ := stream.(interface{ ReportUDPBacklog() })
		var pressure udpPressure
		buf := make([]byte, udpBufSize)
		for {
			n, src, err := relay.ReadFromUDP(buf)
			if err != nil {
				return
			}
			addr, off, err := tunproto.ParseSocksUDPHeader(buf[:n])
			if err != nil {
				continue // malformed or fragmented -> drop
			}
			// The first valid sender owns this association until its control
			// connection closes. Other local sockets must not inject traffic or
			// redirect replies to themselves.
			if known := clientAddr.Load(); known != nil {
				if known.AddrPort() != src.AddrPort() {
					continue
				}
			} else {
				clientAddr.Store(src)
			}
			if reporter != nil {
				depth := len(sendCh)
				if depth < udpQueueDepth/4 {
					pressure.since = time.Time{}
				} else if pressure.observe(time.Now(), depth) {
					reporter.ReportUDPBacklog()
				}
			}
			data := make([]byte, n-off)
			copy(data, buf[off:n])
			select {
			case sendCh <- dgram{addr: addr, data: data}:
			default:
				// tunnel backed up -> drop this datagram
			}
		}
	}()

	// B. Tunnel -> client.
	go func() {
		defer closeAll()
		var rx tunproto.DatagramBuffer
		for {
			addr, payload, err := rx.Read(stream)
			if err != nil {
				return
			}
			ca := clientAddr.Load()
			if ca == nil {
				continue // haven't seen the client's source address yet
			}
			packet := tunproto.BuildSocksUDPHeader(addr, payload)
			// A datagram received at the egress may not fit when its SOCKS
			// address header is added. Drop just that datagram, not the relay.
			if len(packet) > maxUDPv4Payload {
				continue
			}
			if _, err := relay.WriteToUDP(packet, ca); err != nil {
				return
			}
		}
	}()

	// C. Control watchdog: the association ends when the control TCP conn closes.
	go func() {
		defer closeAll()
		_, _ = io.Copy(io.Discard, ctrlConn)
	}()

	<-done
}

// Ignore brief bursts. Repeated saturation refreshes the signal at most
// twice per second without timers or probing traffic.
type udpPressure struct{ since, next time.Time }

func (p *udpPressure) observe(now time.Time, depth int) bool {
	if p.since.IsZero() {
		p.since = now
	}
	if now.Before(p.next) || (depth < udpQueueDepth && now.Sub(p.since) < 50*time.Millisecond) {
		return false
	}
	p.next = now.Add(500 * time.Millisecond)
	return true
}
