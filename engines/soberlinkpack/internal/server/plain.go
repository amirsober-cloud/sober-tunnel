package server

import (
	"context"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/plain/core"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/config"
	plain "github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/plain/server"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/server/transport"
)

// startPlain starts tr on the plain engine.
// onLegacy is called when the other end turns out to run Backpack v2.0.0;
// see compat.go.
func (s *Server) startPlain(ctx context.Context, tr config.TransportType, onLegacy func()) runner {
	c := s.config
	keepAlive := time.Duration(c.Keepalive) * time.Second
	heartbeat := time.Duration(c.Heartbeat) * time.Second

	// The plain engine's own default where none is set: version 1. Backpack's config
	// leaves 0 (negotiate), which this engine has no handshake to settle.
	muxVersion := c.MuxVersion
	if muxVersion != 1 && muxVersion != 2 {
		muxVersion = 1
	}

	// Backpack: the tunnel's encryption; nil (none) leaves the plain wire.
	layer := core.NewLayer(c.EncryptionConfig, c.Token)
	if tr == config.TCP || tr == config.TCPMUX {
		layer = layer.WithStripe(c.SpeedConfig)
	}
	// The limits every other transport applies; the plain engine came without
	// them.
	admit := transport.Admitter(transport.Limits{MaxConnections: c.MaxConnections, BandwidthMbps: c.BandwidthMbps})

	t := plain.NewTcpMuxServer(ctx, &plain.TcpMuxConfig{
		BindAddr:         c.BindAddr,
		Nodelay:          c.Nodelay,
		KeepAlive:        keepAlive,
		Heartbeat:        heartbeat,
		Token:            c.Token,
		ChannelSize:      c.ChannelSize,
		Ports:            c.Ports,
		MuxCon:           c.MuxCon,
		MuxVersion:       muxVersion,
		MaxFrameSize:     c.MaxFrameSize,
		MaxReceiveBuffer: c.MaxReceiveBuffer,
		MaxStreamBuffer:  c.MaxStreamBuffer,
		Sniffer:          c.Sniffer,
		WebPort:          c.WebPort,
		SnifferLog:       c.SnifferLog,
		MSS:              c.MSS,
		SO_RCVBUF:        c.SO_RCVBUF,
		SO_SNDBUF:        c.SO_SNDBUF,
		ProxyProtocol:    c.ProxyProtocol,
		AcceptUDP:        c.ForwardsUDP(),
		UDPOnly:          false,
		OnLegacyClaim:    onLegacy,
		Guard:            s.guard,
		Admit:            admit,
		Layer:            layer,
		Lifetime:         layer.Lifetime,
	}, s.logger)
	go t.Start()
	return t

}
