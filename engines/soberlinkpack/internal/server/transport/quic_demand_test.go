package transport

import (
	"context"
	"net"
	"testing"

	"github.com/quic-go/quic-go"
)

func TestQUICLegacyDemandIsPaced(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := NewQuicServer(ctx, &QuicConfig{ChannelSize: 128, MaxConnections:129}, quietLogger())
	g := s.newGen(ctx)
	f := s.forwarder(g)
	defer func() {
		for len(g.localChannel) > 0 {
			c := <-g.localChannel
			c.conn.Close()
			s.limits.release()
		}
	}()
	for i := 0; i < 128; i++ {
		a, b := net.Pipe()
		defer b.Close()
		if !f.admitUDP(a, "127.0.0.1:80") {
			a.Close()
			t.Fatalf("flow %d refused before the queue filled", i)
		}
	}
	if len(g.reqNewConnChan) != 0 {
		t.Fatal("legacy client receives a burst before pairing")
	}
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	if f.admitUDP(a, "127.0.0.1:80") || len(g.reqNewConnChan) != 0 {
		t.Fatal("full local queue generated extra demand")
	}
	if s.limits.active.Load() != 128 {t.Fatal("rejected flow leaked a slot")}
}

func TestQUICServerStreamCapabilityIsPeerScoped(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	g := &quicGen{ctx:ctx}
	old, next := new(quic.Conn), new(quic.Conn)
	g.client.Store(old)
	if peer, _ := g.serverStreamPeer(); peer != nil {t.Fatal("unnegotiated capability")}
	if !g.enableServerStreams(ctx,old) {t.Fatal("current peer refused")}
	if peer, _ := g.serverStreamPeer(); peer != old {t.Fatal("capability missing")}
	g.client.Store(next)
	if g.enableServerStreams(ctx,old) {t.Fatal("stale capability accepted")}
	if peer, _ := g.serverStreamPeer(); peer != nil {t.Fatal("capability crossed peers")}
	dead, stop := context.WithCancel(ctx)
	stop()
	if g.enableServerStreams(dead,next) {t.Fatal("ended claim accepted")}
	if !g.enableServerStreams(ctx,next) {t.Fatal("new explicit capability refused")}
}
