package transport

import (
	"context"
	"net"
	"testing"
)

// A burst of admitted flows must request streams even when no pairing worker
// is running yet. A full local queue must not create additional demand.
func TestQUICQueuedDemandDoesNotWaitForPairing(t *testing.T) {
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
	if len(g.reqNewConnChan) != 128 {
		t.Fatalf("queued 128 flows but requested %d streams", len(g.reqNewConnChan))
	}
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	if f.admitUDP(a, "127.0.0.1:80") || len(g.reqNewConnChan) != 128 {
		t.Fatal("full local queue generated extra demand")
	}
	if s.limits.active.Load() != 128 {t.Fatal("rejected flow leaked a connection slot")}
}
