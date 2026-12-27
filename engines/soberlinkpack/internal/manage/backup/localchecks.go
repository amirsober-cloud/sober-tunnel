package backup

import (
	"context"
	"fmt"
	"time"
)

// Two fresh positive readings avoid accepting a service while it is
// starting and immediately crashing. Never require traffic from a peer.
func waitLocal(timeout time.Duration, check func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return waitStable(ctx, time.Second, check)
}

func waitStable(ctx context.Context, interval time.Duration, check func(context.Context) error) error {
	var last error
	ready := false
	for {
		probe, stop := context.WithTimeout(ctx, 3*time.Second)
		err := check(probe)
		stop()
		if err == nil && ready && ctx.Err() == nil {
			return nil
		}
		ready = err == nil
		if err != nil {
			last = err
		}
		select {
		case <-ctx.Done():
			if last != nil {
				return fmt.Errorf("local readiness timed out: %w", last)
			}
			return fmt.Errorf("service did not stabilize: %w", ctx.Err())
		case <-time.After(interval):
		}
	}
}
