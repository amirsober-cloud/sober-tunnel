package transport

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestWSDemandRetainsBurstAtReservationLimit(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	requests := make(chan time.Time, wsDemandMax)
	const count, cap = 128, 4
	for i := 0; i < count; i++ { requests <- time.Now().Add(3*time.Second) }
	var occupied atomic.Int32
	occupied.Store(cap)
	launched := make(chan func(), cap)
	denied := make(chan struct{}, 1)
	reserve := func() (func(), bool) {
		if occupied.Add(1) > cap {
			occupied.Add(-1)
			select { case denied <- struct{}{}: default: }
			return nil, false
		}
		return func(){ occupied.Add(-1) }, true
	}
	done := make(chan struct{})
	go func(){
		defer close(done)
		serveWSDemand(ctx, requests, reserve, func(release func()) bool{
			launched <- release
			return true
		})
	}()
	select {
	case <-denied:
	case <-time.After(time.Second): t.Fatal("did not encounter reservation limit")
	}
	occupied.Add(-cap)
	for i:=0; i<count; i++ {
		select {
		case release:=<-launched: release()
		case <-time.After(2*time.Second): t.Fatalf("lost demand after %d launches", i)
		}
	}
	if got:=occupied.Load(); got!=0 { t.Fatalf("leaked %d reservations",got) }
	cancel()
	select { case <-done: case <-time.After(time.Second): t.Fatal("worker survived cancellation") }
}

func TestWSDemandExpiresAndDoesNotReplay(t *testing.T) {
	ctx,cancel:=context.WithCancel(context.Background())
	defer cancel()
	requests:=make(chan time.Time,2)
	requests<-time.Now().Add(-time.Second)
	requests<-time.Now().Add(time.Second)
	close(requests)
	launched:=make(chan struct{},2)
	done:=make(chan struct{})
	go func(){
		defer close(done)
		serveWSDemand(ctx,requests,func()(func(),bool){return func(){},true},
			func(release func())bool{release(); launched<-struct{}{};return true})
	}()
	select{case <-launched:case <-time.After(time.Second):t.Fatal("valid demand not launched")}
	select{case <-done:case <-time.After(time.Second):t.Fatal("worker did not stop on closed queue")}
	if len(launched)!=0 { t.Fatal("expired demand replayed") }
}

func TestWSDemandReleasesReservationWhenGenerationSealed(t *testing.T) {
	ctx,cancel:=context.WithCancel(context.Background())
	defer cancel()
	requests:=make(chan time.Time,1)
	requests<-time.Now().Add(time.Second)
	var released atomic.Int32
	done:=make(chan struct{})
	go func(){
		defer close(done)
		serveWSDemand(ctx,requests,func()(func(),bool){return func(){released.Add(1)},true},
			func(func())bool{return false})
	}()
	select{case <-done:case <-time.After(time.Second):t.Fatal("worker did not stop")}
	if released.Load()!=1 { t.Fatalf("reservation release count %d",released.Load()) }
}

func TestTryGoDoesNotRegisterInStoppedGeneration(t *testing.T) {
	var state clientState
	ctx,cancel:=context.WithCancel(context.Background())
	state.Reset(ctx,cancel,nil)
	state.Stop()
	if state.TryGo(func(){ t.Error("work attached to stopped generation") }) {
		t.Fatal("accepted worker in stopped generation")
	}
	state.Wait()
}
