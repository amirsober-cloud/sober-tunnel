package ingress

import (
	"fmt"
	"net"
	"reflect"
	"syscall"
	"testing"
	"time"
)

type scriptedAccept struct {
	conn net.Conn
	err  error
}

type scriptedSocksListener struct {
	t       *testing.T
	results []scriptedAccept
	calls   int
}

func (l *scriptedSocksListener) Accept() (net.Conn, error) {
	l.t.Helper()
	if l.calls >= len(l.results) {
		l.t.Fatal("Accept retried beyond listener closure")
	}
	r := l.results[l.calls]
	l.calls++
	return r.conn, r.err
}
func (l *scriptedSocksListener) Close() error   { return nil }
func (l *scriptedSocksListener) Addr() net.Addr { return &net.TCPAddr{} }

func TestSOCKSAcceptClosedStops(t *testing.T) {
	for _, err := range []error{net.ErrClosed, fmt.Errorf("wrapped: %w", net.ErrClosed)} {
		l := &scriptedSocksListener{t: t, results: []scriptedAccept{{err: err}}}
		acceptSOCKSConnections(l, func(net.Conn) { t.Fatal("unexpected connection") }, func(time.Duration) { t.Fatal("closed listener must not retry") })
		if l.calls != 1 {
			t.Fatalf("accept calls = %d", l.calls)
		}
	}
}

func TestSOCKSAcceptBackoffCapAndReset(t *testing.T) {
	c1, p1 := net.Pipe()
	defer c1.Close()
	defer p1.Close()
	c2, p2 := net.Pipe()
	defer c2.Close()
	defer p2.Close()
	l := &scriptedSocksListener{t: t}
	for i := 0; i < 10; i++ {
		l.results = append(l.results, scriptedAccept{err: &net.OpError{Op: "accept", Net: "tcp", Err: syscall.EMFILE}})
	}
	l.results = append(l.results, scriptedAccept{conn: c1}, scriptedAccept{err: syscall.EMFILE}, scriptedAccept{conn: c2}, scriptedAccept{err: net.ErrClosed})
	var sleeps []time.Duration
	var dispatched []net.Conn
	acceptSOCKSConnections(l, func(c net.Conn) { dispatched = append(dispatched, c) }, func(d time.Duration) { sleeps = append(sleeps, d) })
	want := []time.Duration{5, 10, 20, 40, 80, 160, 320, 640, 1000, 1000, 5}
	for i := range want {
		want[i] *= time.Millisecond
	}
	if !reflect.DeepEqual(sleeps, want) {
		t.Fatalf("retry pauses = %v, want %v", sleeps, want)
	}
	if !reflect.DeepEqual(dispatched, []net.Conn{c1, c2}) {
		t.Fatalf("wrong dispatch count/order: %d", len(dispatched))
	}
	if l.calls != len(l.results) {
		t.Fatalf("accepted %d of %d results", l.calls, len(l.results))
	}
}

func TestSOCKSAcceptHealthyNeverSleeps(t *testing.T) {
	const n = 128
	l := &scriptedSocksListener{t: t}
	// The handler receives exactly the accepted connection, with no delay.
	for i := 0; i < n; i++ {
		c, p := net.Pipe()
		defer p.Close()
		defer c.Close()
		l.results = append(l.results, scriptedAccept{conn: c})
	}
	l.results = append(l.results, scriptedAccept{err: net.ErrClosed})
	count := 0
	acceptSOCKSConnections(l, func(c net.Conn) {
		if c != l.results[count].conn {
			t.Fatal("connection order changed")
		}
		count++
	}, func(time.Duration) { t.Fatal("healthy accept delayed") })
	if count != n {
		t.Fatalf("dispatched %d of %d", count, n)
	}
}

func TestSOCKSAcceptRealListenerClose(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	done := make(chan struct{})
	dispatched := make(chan struct{}, 1)
	go func() {
		defer close(done)
		acceptSOCKSConnections(l, func(c net.Conn) { c.Close(); dispatched <- struct{}{} }, time.Sleep)
	}()
	c, err := net.DialTimeout("tcp", l.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	select {
	case <-dispatched:
	case <-time.After(time.Second):
		t.Fatal("connection was not dispatched")
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("closed listener did not terminate")
	}
}
