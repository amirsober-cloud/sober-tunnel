package webui

import "sync"

// coalescer shares work between requests that arrive together, without ever
// answering one with a result gathered before it arrived.
//
// The panel's pages, the Telegram bot and a second browser tab all poll the
// tunnel list, and each answer reads every config file and asks systemd and the
// socket table about every tunnel. When several ask at once the gathering is
// done once for all of them rather than once each.
//
// It is not a cache, and there is no lifetime to get wrong: a request that
// arrives while a gathering is running waits for the NEXT one, which starts
// after it arrived, so a tunnel started a moment ago is never reported as
// stopped. At most one gathering runs and one waits; any number of requests
// share the one that waits.
type coalescer[T any] struct {
	mu      sync.Mutex
	running bool
	next    *flight[T] // the gathering that has not started yet, shared by its waiters
}

type flight[T any] struct {
	ready   chan struct{}
	done    chan struct{}
	val     T
	failure any
}

// The first waiter owns the next call. Keep gather on an HTTP handler
// goroutine so the server can recover a panic without losing future polls.
func (c *coalescer[T]) do(gather func() T) T {
	c.mu.Lock()
	if !c.running {
		c.running = true
		c.mu.Unlock()
		defer c.finish()
		return gather()
	}
	if f := c.next; f != nil {
		c.mu.Unlock()
		<-f.done
		if f.failure != nil {
			panic(f.failure)
		}
		return f.val
	}
	f := &flight[T]{ready: make(chan struct{}), done: make(chan struct{})}
	c.next = f
	c.mu.Unlock()
	<-f.ready
	defer c.finish()
	defer func() {
		f.failure = recover()
		close(f.done)
		if f.failure != nil {
			panic(f.failure)
		}
	}()
	f.val = gather()
	return f.val
}

func (c *coalescer[T]) finish() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.next == nil {
		c.running = false
		return
	}
	close(c.next.ready)
	c.next = nil
}
