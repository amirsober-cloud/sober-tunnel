package transport

import (
	"context"
	"net"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/metrics"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/utils"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/utils/handlers"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/utils/network"
	"github.com/quic-go/quic-go"
)

// Install and inspect the capability under the seat lock. A belated signal
// from a replaced control loop cannot activate it for another connection.
func (g *quicGen) enableServerStreams(ctx context.Context, peer *quic.Conn) bool {
	return g.seat.admit(g.ctx, func(context.Context) bool {
		if ctx.Err() != nil || peer == nil || g.client.Load() != peer {
			return false
		}
		g.serverStreams.Store(peer)
		return true
	})
}

func (g *quicGen) serverStreamPeer() (peer *quic.Conn, ctx context.Context) {
	g.seat.admit(g.ctx, func(seatCtx context.Context) bool {
		p := g.serverStreams.Load()
		if p == nil || p != g.client.Load() {
			return false
		}
		peer, ctx = p, seatCtx
		return true
	})
	return
}

// Prefer an existing ready stream when there is one. Otherwise, initiate a
// bidirectional stream directly instead of round-tripping a request through
// the client's idle-stream pool. The four existing pairing workers, same
// local deadline and same connection/traffic limiter still govern admission.
func (s *QuicTransport) pairServerStream(g *quicGen, seatCtx context.Context, peer *quic.Conn, local LocalTCPConn) {
	if seatCtx.Err() == nil && !expired(local) {
		var pooled net.Conn
		g.seat.admit(g.ctx, func(context.Context) bool {
			if g.client.Load() != peer || seatCtx.Err() != nil {
				return false
			}
			select {
			case pooled = <-g.tunnelChannel:
				return true
			default:
				return false
			}
		})
		if pooled != nil {
			if pooled.SetWriteDeadline(time.Now().Add(pairingWait(local.timeCreated))) == nil {
				err := utils.SendBinaryString(pooled, local.remoteAddr)
				_ = pooled.SetWriteDeadline(time.Time{})
				if err == nil && seatCtx.Err() == nil {
					s.relayQUIC(g, pooled, local)
					return
				}
			}
			_ = pooled.Close()
		}
	}
	// The local connection still has its original total pairing budget.
	if seatCtx.Err() != nil || expired(local) {
		drop(local, s.limits, s.logger)
		return
	}
	attempt, cancel := context.WithTimeout(seatCtx, pairingWait(local.timeCreated))
	defer cancel()
	stream, err := peer.OpenStreamSync(attempt)
	if err != nil {
		drop(local, s.limits, s.logger)
		return
	}
	st := network.NewQUICStreamConn(stream, peer)
	stop := context.AfterFunc(attempt, func() { _ = st.Close() })
	defer stop()
	proof, err := network.QUICServerProof(peer, s.config.Token)
	if err == nil {
		err = st.SetWriteDeadline(time.Now().Add(pairingWait(local.timeCreated)))
	}
	if err == nil {
		err = utils.SendBinaryTransportString(st, proof, utils.SG_TCP)
	}
	if err == nil {
		err = utils.SendBinaryString(st, local.remoteAddr)
	}
	// Stop the attempt closer before clearing the write deadline; an
	// already-expired attempt must never escape into the relay.
	if !stop() || err != nil || attempt.Err() != nil {
		_ = st.Close()
		drop(local, s.limits, s.logger)
		return
	}
	if err := st.SetWriteDeadline(time.Time{}); err != nil {
		_ = st.Close()
		drop(local, s.limits, s.logger)
		return
	}
	if g.serverStreamUsed.CompareAndSwap(false, true) {
		s.logger.Debug("QUIC server-originated data stream opened")
	}
	s.relayQUIC(g, st, local)
}

func (s *QuicTransport) relayQUIC(g *quicGen, st net.Conn, local LocalTCPConn) {
	go func() {
		defer s.limits.release()
		handlers.TCPConnectionHandler(g.ctx,
			s.config.ProxyProtocol && !isUDPFlow(local.conn),
			local.conn, metrics.CountedConn(st), s.logger,
			g.usageMonitor, localForwardPort(local.conn), s.config.Sniffer)
	}()
}
