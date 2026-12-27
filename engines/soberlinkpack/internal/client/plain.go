package client

import (
	"context"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/plain/core"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/config"
	plain "github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/plain/client"
)

// startPlain starts tr on the plain engine.
// onLegacy is called when the Iran server turns out to run Backpack v2.0.0;
// see compat.go.
func (c *Client) startPlain(ctx context.Context, tr config.TransportType, route *core.Route, onLegacy func()) runner {
	cfg := c.config
	keepAlive := time.Duration(cfg.Keepalive) * time.Second
	retry := time.Duration(cfg.RetryInterval) * time.Second
	dialTimeout := time.Duration(cfg.DialTimeout) * time.Second

	// The plain engine's own default where none is set: version 1. Backpack's config
	// leaves 0 (negotiate), which this engine has no handshake to settle.
	muxVersion := cfg.MuxVersion
	if muxVersion != 1 && muxVersion != 2 {
		muxVersion = 1
	}

	// Backpack: the tunnel's encryption; nil (none) leaves the plain wire.
	layer := core.NewLayer(cfg.EncryptionConfig, cfg.Token).ForHost(cfg.RemoteAddr)
	if tr == config.TCP || tr == config.TCPMUX {
		layer = layer.WithStripe(cfg.SpeedConfig)
	}

	t := plain.NewMuxClient(ctx, &plain.TcpMuxConfig{
		RemoteAddr:       cfg.RemoteAddr,
		Nodelay:          cfg.Nodelay,
		KeepAlive:        keepAlive,
		RetryInterval:    retry,
		DialTimeOut:      dialTimeout,
		ConnPoolSize:     cfg.ConnectionPool,
		Token:            cfg.Token,
		MuxVersion:       muxVersion,
		MaxFrameSize:     cfg.MaxFrameSize,
		MaxReceiveBuffer: cfg.MaxReceiveBuffer,
		MaxStreamBuffer:  cfg.MaxStreamBuffer,
		Sniffer:          cfg.Sniffer,
		WebPort:          cfg.WebPort,
		SnifferLog:       cfg.SnifferLog,
		AggressivePool:   cfg.AggressivePool,
		MSS:              cfg.MSS,
		SO_RCVBUF:        cfg.SO_RCVBUF,
		SO_SNDBUF:        cfg.SO_SNDBUF,
		OnLegacyServer:   onLegacy,
		Guard:            c.guard,
		Route:            route,
		Layer:            layer,
	}, c.logger)
	go t.Start()
	return t

}
