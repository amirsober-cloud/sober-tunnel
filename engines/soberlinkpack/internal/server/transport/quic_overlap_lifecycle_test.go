package transport

import (
	"context"
	"net"
	"testing"
	"time"
)

func TestQUICOverlapWorkersReleaseSlotsOnSeatReplacement(t *testing.T) {
	genCtx, cancelGen := context.WithCancel(context.Background())
	defer cancelGen()
	ctx, cancel := context.WithCancel(genCtx)
	defer cancel()
	const extra = 4
	s := &QuicTransport{
		lifecycle: lifecycle{logger: quietLog()},
		limits: newLimiter(Limits{MaxConnections: extra}),
	}
	g := &quicGen{
		ctx: genCtx,
		localChannel: make(chan LocalTCPConn, extra),
		tunnelChannel: make(chan net.Conn),
		reqNewConnChan: make(chan struct{}, extra),
	}
	requests := make(chan struct{}, extra)
	locals := make([]*pairedConn, extra)
	for i:=range locals {
		if !s.limits.acquire() { t.Fatal("setup limiter") }
		locals[i]=&pairedConn{}
		g.localChannel <- LocalTCPConn{conn:locals[i],timeCreated:nowMillis()}
	}
	done:=s.startQUICOverlap(g,ctx,requests,extra)
	for i:=0;i<extra;i++ {
		select {
		case <-requests:
		case <-time.After(time.Second): t.Fatal("extra pairing worker did not ask for a stream")
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second): t.Fatal("seat workers did not stop before replacement")
	}
	if s.limits.active.Load()!=0 { t.Fatal("seat workers leaked slots") }
	for _,local:=range locals { if !local.wasClosed(){t.Fatal("unpaired socket leaked")} }
	if len(g.reqNewConnChan)!=0 { t.Fatal("extra request escaped into the generation queue") }
}
