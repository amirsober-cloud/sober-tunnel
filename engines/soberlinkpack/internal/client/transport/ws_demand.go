package transport

import (
	"context"
	"time"
)

// Deferred pool demand is bounded in both count and age. We never raise the
// existing socket/dial limit, and we never replay demand across generations.
// A control request is authenticated by the existing WS control channel.
const (
	wsDemandMax = 2048
	wsDemandAge = 3 * time.Second
	wsDemandRetry = 10 * time.Millisecond
)

// serveWSDemand retains a request rejected by the local reservation ceiling
// until a slot opens or the request expires. It sleeps only while demand is
// outstanding: no extra network probes, idle polling or goroutine per waiter.
// reserve must be nonblocking; launch owns the release after returning true.
func serveWSDemand(ctx context.Context, requests <-chan time.Time,
	reserve func() (func(), bool), launch func(func()) bool) {
	serveWSDemandObserved(ctx, requests, reserve, launch, nil)
}

// Optional local diagnostic observer; the queue and expiry semantics are unchanged.
func serveWSDemandObserved(ctx context.Context, requests <-chan time.Time,
	reserve func() (func(), bool), launch func(func()) bool,
	observe func(string, time.Duration, int)) {
	for {
		select {
		case <-ctx.Done():
			return
		case deadline, ok := <-requests:
			if !ok { return }
			attempts := 0
			event := "expired"
			for ctx.Err() == nil && time.Now().Before(deadline) {
				attempts++
				release, ok := reserve()
				if ok {
					if ctx.Err() != nil || !time.Now().Before(deadline) {
						release()
					} else if !launch(release) {
						// The generation was sealed before registering the worker.
						release()
						return
					} else {
						event = "launched"
					}
					break
				}
				wait := min(wsDemandRetry, time.Until(deadline))
				timer := time.NewTimer(wait)
				select {
				case <-ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
				}
			}
			if observe != nil {
				observe(event, time.Since(deadline.Add(-wsDemandAge)), attempts)
			}
		}
	}
}
