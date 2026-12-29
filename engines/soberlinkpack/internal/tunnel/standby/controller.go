// Package standby is an isolated active/standby policy and lifecycle contract.
// It does not start transports, change existing configurations or perform probes.
// Callers must supply fresh, authenticated service health from both routes.
package standby

import (
	"context"
	"fmt"
	"sync"
	"time"
)

type Route uint8

const (
	None Route = iota
	Primary
	Backup
)

type Health uint8

const (
	Unknown Health = iota
	Healthy
	Unhealthy
)

// Config requires explicit positive intervals. No existing tunnel defaults change.
type Config struct {
	FailoverDelay time.Duration
	FailbackDelay time.Duration
	MaxSampleGap  time.Duration
	DrainTimeout  time.Duration
	StartTimeout  time.Duration
}

type Observation struct {
	At      time.Time
	Primary Health
	Backup  Health
}

// Lifecycle is implemented by a future transport adapter. Stop must stop
// admissions, drain or close sessions, and confirm ALL owned resources have
// been released before returning nil. Start must verify identity and service
// readiness, and clean up partial starts on failure. Both must honor ctx.
// A callback must not re-enter the controller. An error halts automatic
// switching: never bind a second route after uncertain cleanup.
type Lifecycle interface {
	Stop(context.Context, Route) error
	Start(context.Context, Route) error
}

type State struct {
	Active  Route
	Faulted bool // ownership may be uncertain; operator reconciliation required
}

type track struct {
	health Health
	since  time.Time
}

func (t *track) observe(at time.Time, h Health, reset bool) {
	if reset || h != t.health || t.since.IsZero() {
		t.health, t.since = h, at
	}
}

func (t track) held(at time.Time, h Health, delay time.Duration) bool {
	return t.health == h && !t.since.IsZero() && at.Sub(t.since) >= delay
}

// Controller serializes decisions and lifecycle operations. It is not in the
// packet path. Existing tunnels do not instantiate this experimental type.
type Controller struct {
	mu      sync.Mutex
	cfg     Config
	life    Lifecycle
	state   State
	last    time.Time
	primary track
	backup  track
}

func New(cfg Config, active Route, life Lifecycle) (*Controller, error) {
	if cfg.FailoverDelay <= 0 || cfg.FailbackDelay <= 0 ||
		cfg.MaxSampleGap <= 0 || cfg.DrainTimeout <= 0 || cfg.StartTimeout <= 0 {
		return nil, fmt.Errorf("all standby intervals must be positive")
	}
	if active != Primary && active != Backup {
		return nil, fmt.Errorf("initial route must have a confirmed owner")
	}
	if life == nil {
		return nil, fmt.Errorf("standby lifecycle is required")
	}
	return &Controller{cfg: cfg, life: life, state: State{Active: active}}, nil
}

func (c *Controller) Snapshot() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

// Step applies a complete observation. Unknown, stale, out-of-order and
// interrupted samples cannot establish a continuous health window. The
// caller supplies observations at a cadence no slower than MaxSampleGap.
func (c *Controller) Step(ctx context.Context, o Observation) (State, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state.Faulted {
		return c.state, fmt.Errorf("standby lifecycle requires reconciliation")
	}
	if err := ctx.Err(); err != nil {
		return c.state, err
	}
	if o.At.IsZero() || (!c.last.IsZero() && !o.At.After(c.last)) ||
		o.Primary > Unhealthy || o.Backup > Unhealthy {
		return c.state, fmt.Errorf("invalid or out-of-order health observation")
	}
	reset := c.last.IsZero() || o.At.Sub(c.last) > c.cfg.MaxSampleGap
	c.primary.observe(o.At, o.Primary, reset)
	c.backup.observe(o.At, o.Backup, reset)
	c.last = o.At

	next := None
	switch c.state.Active {
	case Primary:
		if c.primary.held(o.At, Unhealthy, c.cfg.FailoverDelay) && o.Backup == Healthy {
			next = Backup
		}
	case Backup:
		// Prefer a stable primary. If the backup itself fails, use the
		// shorter failure window only when primary health is also sustained.
		if c.primary.held(o.At, Healthy, c.cfg.FailbackDelay) ||
			(c.backup.held(o.At, Unhealthy, c.cfg.FailoverDelay) &&
				c.primary.held(o.At, Healthy, c.cfg.FailoverDelay)) {
			next = Primary
		}
	}
	if next == None {
		return c.state, nil
	}

	// Never start the replacement unless stop confirms resource release.
	old := c.state.Active
	c.state = State{Faulted: true}
	stopCtx, cancel := context.WithTimeout(ctx, c.cfg.DrainTimeout)
	err := c.life.Stop(stopCtx, old)
	if err == nil {
		err = stopCtx.Err()
	}
	cancel()
	if err != nil {
		return c.state, fmt.Errorf("stop route %d: %w", old, err)
	}

	startCtx, cancel := context.WithTimeout(ctx, c.cfg.StartTimeout)
	err = startCtx.Err()
	if err == nil {
		err = c.life.Start(startCtx, next)
		if err == nil {
			err = startCtx.Err()
		}
	}
	cancel()
	if err != nil {
		return c.state, fmt.Errorf("start route %d: %w", next, err)
	}
	c.state = State{Active: next}
	// Start a new health window after every successful transition.
	c.primary, c.backup = track{}, track{}
	return c.state, nil
}
