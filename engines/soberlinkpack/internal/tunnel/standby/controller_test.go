package standby

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"testing"
	"time"
)

func testConfig() Config {
	return Config{10 * time.Second, 60 * time.Second, 5 * time.Second, time.Second, time.Second}
}

type fakeLifecycle struct {
	owner             Route
	calls             []string
	stopErr, startErr error
}

func (f *fakeLifecycle) Stop(ctx context.Context, route Route) error {
	f.calls = append(f.calls, fmt.Sprintf("stop:%d", route))
	if f.owner != route {
		return errors.New("wrong owner")
	}
	if f.stopErr != nil {
		return f.stopErr
	}
	f.owner = None
	return nil
}

func (f *fakeLifecycle) Start(ctx context.Context, route Route) error {
	f.calls = append(f.calls, fmt.Sprintf("start:%d", route))
	if f.owner != None {
		return errors.New("two owners")
	}
	if f.startErr != nil {
		return f.startErr
	}
	f.owner = route
	return nil
}

var base = time.Unix(1000, 0)

func step(t *testing.T, c *Controller, sec int, p, b Health, want Route) {
	t.Helper()
	got, err := c.Step(context.Background(), Observation{base.Add(time.Duration(sec) * time.Second), p, b})
	if err != nil || got != (State{Active: want}) {
		t.Fatalf("at %d: state %+v, err %v, want %d", sec, got, err, want)
	}
}

func newFake(t *testing.T) (*Controller, *fakeLifecycle) {
	t.Helper()
	f := &fakeLifecycle{owner: Primary}
	c, err := New(testConfig(), Primary, f)
	if err != nil {
		t.Fatal(err)
	}
	return c, f
}

func TestHysteresisAndNoFlapping(t *testing.T) {
	c, f := newFake(t)
	step(t, c, 0, Unhealthy, Healthy, Primary)
	step(t, c, 5, Unhealthy, Healthy, Primary)
	step(t, c, 9, Healthy, Healthy, Primary)
	step(t, c, 10, Unhealthy, Healthy, Primary)
	step(t, c, 15, Unhealthy, Healthy, Primary)
	step(t, c, 20, Unhealthy, Healthy, Backup)
	for i := 25; i <= 80; i += 5 {
		step(t, c, i, Healthy, Healthy, Backup)
	}
	step(t, c, 85, Healthy, Healthy, Primary)
	if fmt.Sprint(f.calls) != "[stop:1 start:2 stop:2 start:1]" {
		t.Fatalf("unexpected lifecycle: %v", f.calls)
	}
}

func TestUnknownGapAndUnavailableBackupDoNotSwitch(t *testing.T) {
	c, f := newFake(t)
	step(t, c, 0, Unhealthy, Healthy, Primary)
	step(t, c, 5, Unknown, Healthy, Primary)
	step(t, c, 10, Unhealthy, Healthy, Primary)
	step(t, c, 20, Unhealthy, Healthy, Primary) // missed health samples
	step(t, c, 25, Unhealthy, Unhealthy, Primary)
	step(t, c, 30, Unhealthy, Unknown, Primary)
	step(t, c, 35, Unhealthy, Unhealthy, Primary)
	if len(f.calls) != 0 {
		t.Fatal(f.calls)
	}
	step(t, c, 40, Unhealthy, Healthy, Backup)
}

func TestEmergencyReturnRequiresSustainedHealth(t *testing.T) {
	c, f := newFake(t)
	step(t, c, 0, Unhealthy, Healthy, Primary)
	step(t, c, 5, Unhealthy, Healthy, Primary)
	step(t, c, 10, Unhealthy, Healthy, Backup)
	step(t, c, 15, Healthy, Unhealthy, Backup)
	step(t, c, 20, Healthy, Unhealthy, Backup)
	step(t, c, 25, Healthy, Unhealthy, Primary)
	if f.owner != Primary {
		t.Fatal(f.owner)
	}
}

func TestUnconfirmedStopAndStartFailureHalt(t *testing.T) {
	for _, stopFails := range []bool{true, false} {
		c, f := newFake(t)
		if stopFails {
			f.stopErr = context.DeadlineExceeded
		} else {
			f.startErr = errors.New("readiness failed")
		}
		step(t, c, 0, Unhealthy, Healthy, Primary)
		step(t, c, 5, Unhealthy, Healthy, Primary)
		got, err := c.Step(context.Background(), Observation{base.Add(10*time.Second), Unhealthy, Healthy})
		if err == nil || !got.Faulted || got.Active != None {
			t.Fatalf("unsafe state: %+v %v", got, err)
		}
		wantCalls := 2
		if stopFails {
			wantCalls = 1
		}
		if len(f.calls) != wantCalls {
			t.Fatal(f.calls)
		}
		_, err = c.Step(context.Background(), Observation{base.Add(15*time.Second), Healthy, Healthy})
		if err == nil || len(f.calls) != wantCalls {
			t.Fatal("automatic restart after uncertain lifecycle")
		}
	}
}

func TestConcurrentDuplicateObservationsDoNotDoubleSwitch(t *testing.T) {
	c, f := newFake(t)
	step(t, c, 0, Unhealthy, Healthy, Primary)
	step(t, c, 5, Unhealthy, Healthy, Primary)
	var wg sync.WaitGroup
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = c.Step(context.Background(), Observation{base.Add(10*time.Second), Unhealthy, Healthy})
			_ = c.Snapshot()
		}()
	}
	wg.Wait()
	if c.Snapshot() != (State{Active: Backup}) || fmt.Sprint(f.calls) != "[stop:1 start:2]" {
		t.Fatalf("duplicate transition: %+v %v", c.Snapshot(), f.calls)
	}
}

// loopbackLifecycle is a test adapter, NOT a production transport. It
// owns one real TCP listener, waits for all handlers on Stop, and rebinds
// the same port on Start. Only loopback is used.
type loopbackLifecycle struct {
	addr string
	ln net.Listener
	owner Route
	done chan struct{}
	accepted chan struct{}
	listenerClosed chan struct{}
}

func (l *loopbackLifecycle) Start(ctx context.Context, r Route) error {
	if l.ln != nil {
		return errors.New("listener still owned")
	}
	addr := l.addr
	if addr == "" {
		addr = "127.0.0.1:0"
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	l.addr, l.ln, l.owner, l.done = ln.Addr().String(), ln, r, make(chan struct{})
	l.accepted, l.listenerClosed = make(chan struct{}, 64), make(chan struct{})
	accepted := l.accepted
	done := l.done
	go func() {
		var handlers sync.WaitGroup
		defer close(done)
		defer handlers.Wait()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			select {
			case accepted <- struct{}{}:
			default:
			}
			handlers.Add(1)
			go func() {
				defer handlers.Done()
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(4 * time.Second))
				var data [64]byte
				if _, err := io.ReadFull(conn, data[:]); err == nil {
					_, _ = conn.Write(data[:])
				}
			}()
		}
	}()
	return nil
}

func (l *loopbackLifecycle) Stop(ctx context.Context, r Route) error {
	if l.ln == nil || l.owner != r {
		return errors.New("invalid listener owner")
	}
	if err := l.ln.Close(); err != nil {
		return err
	}
	close(l.listenerClosed)
	select {
	case <-l.done:
		l.ln, l.owner = nil, None
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func checkLoad(t *testing.T, addr string) {
	t.Helper()
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			conn, err := net.DialTimeout("tcp", addr, time.Second)
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(4 * time.Second))
			var sent, received [64]byte
			for i := range sent {
				sent[i] = byte(i)
			}
			if _, err = conn.Write(sent[:]); err != nil {
				t.Error(err)
				return
			}
			if _, err = io.ReadFull(conn, received[:]); err != nil || received != sent {
				t.Errorf("echo mismatch: %v", err)
			}
		}()
	}
	wg.Wait()
}

func TestLoopbackExclusivePortRepeatedSwitches(t *testing.T) {
	l := &loopbackLifecycle{}
	ctx := context.Background()
	if err := l.Start(ctx, Primary); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if l.ln != nil {
			_ = l.Stop(ctx, l.owner)
		}
	})
	c, err := New(testConfig(), Primary, l)
	if err != nil {
		t.Fatal(err)
	}
	addr := l.addr
	for round := 0; round < 8; round++ {
		offset := round * 100
		checkLoad(t, addr)
		step(t, c, offset, Unhealthy, Healthy, Primary)
		step(t, c, offset+5, Unhealthy, Healthy, Primary)
		step(t, c, offset+10, Unhealthy, Healthy, Backup)
		checkLoad(t, addr)
		for j := 15; j <= 70; j += 5 {
			step(t, c, offset+j, Healthy, Healthy, Backup)
		}
		step(t, c, offset+75, Healthy, Healthy, Primary)
		checkLoad(t, addr)
	}
	if err := l.Stop(ctx, Primary); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("port not released: %v", err)
	}
	_ = ln.Close()
}

func TestInvalidConfigAndCancelledStep(t *testing.T) {
	f := &fakeLifecycle{owner: Primary}
	if _, err := New(Config{}, Primary, f); err == nil {
		t.Fatal("zero intervals accepted")
	}
	if _, err := New(testConfig(), None, f); err == nil {
		t.Fatal("unknown initial owner accepted")
	}
	c, _ := newFake(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got, err := c.Step(ctx, Observation{base, Unhealthy, Healthy})
	if err == nil || got.Active != Primary || got.Faulted {
		t.Fatalf("cancel changed active route: %+v %v", got, err)
	}
}

func TestLoopbackDrainsInFlightConnectionsBeforeRebind(t *testing.T) {
	l := &loopbackLifecycle{}
	ctx := context.Background()
	if err := l.Start(ctx, Primary); err != nil {
		t.Fatal(err)
	}
	cfg := testConfig()
	cfg.DrainTimeout = 6 * time.Second
	c, err := New(cfg, Primary, l)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if l.ln != nil {
			_ = l.Stop(ctx, l.owner)
		}
	})
	const clients = 32
	conns := make([]net.Conn, 0, clients)
	for i := 0; i < clients; i++ {
		conn, err := net.DialTimeout("tcp", l.addr, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		conns = append(conns, conn)
		_ = conn.SetDeadline(time.Now().Add(4 * time.Second))
		if _, err := conn.Write([]byte{7}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < clients; i++ {
		select {
		case <-l.accepted:
		case <-time.After(time.Second):
			t.Fatal("client was not accepted")
		}
	}

	step(t, c, 0, Unhealthy, Healthy, Primary)
	step(t, c, 5, Unhealthy, Healthy, Primary)
	closed := l.listenerClosed
	addr := l.addr
	finished := make(chan error, 1)
	done := make(chan struct{})
	t.Cleanup(func() { <-done })
	go func() {
		defer close(done)
		st, err := c.Step(ctx, Observation{base.Add(10*time.Second), Unhealthy, Healthy})
		if err == nil && st.Active != Backup {
			err = fmt.Errorf("wrong route: %+v", st)
		}
		finished <- err
	}()
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("did not begin draining")
	}
	select {
	case err := <-finished:
		t.Fatalf("switch completed while old connections were open: %v", err)
	default:
	}
	for _, conn := range conns {
		var remaining [63]byte
		if _, err := conn.Write(remaining[:]); err != nil {
			t.Error(err)
			_ = conn.Close()
			continue
		}
		var received [64]byte
		if _, err := io.ReadFull(conn, received[:]); err != nil || received[0] != 7 {
			t.Errorf("in-flight connection did not drain: %v", err)
		}
		_ = conn.Close()
	}
	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(7 * time.Second):
		t.Fatal("drain did not finish")
	}
	checkLoad(t, addr)
}

type deadlineLifecycle struct {
	started bool
}

func (l *deadlineLifecycle) Stop(ctx context.Context, route Route) error {
	<-ctx.Done()
	return ctx.Err()
}
func (l *deadlineLifecycle) Start(ctx context.Context, route Route) error {
	l.started = true
	return nil
}

func TestDrainDeadlinePreventsSecondStart(t *testing.T) {
	cfg := testConfig()
	cfg.DrainTimeout = time.Millisecond
	l := &deadlineLifecycle{}
	c, err := New(cfg, Primary, l)
	if err != nil {
		t.Fatal(err)
	}
	step(t, c, 0, Unhealthy, Healthy, Primary)
	step(t, c, 5, Unhealthy, Healthy, Primary)
	got, err := c.Step(context.Background(), Observation{base.Add(10*time.Second), Unhealthy, Healthy})
	if !errors.Is(err, context.DeadlineExceeded) || !got.Faulted || l.started {
		t.Fatalf("unsafe deadline: %+v %v, start=%v", got, err, l.started)
	}
}
