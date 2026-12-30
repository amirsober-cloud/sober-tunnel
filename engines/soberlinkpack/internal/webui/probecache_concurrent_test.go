package webui

import (
	"sync/atomic"
	"testing"
	"time"
)

// Hold the first underlying operation open while 16 readers arrive. Every
// caller must receive the real result and the operation must run only once.
func checkConcurrentColdLookup[T comparable](t *testing.T, want T, cached func(func() T) T) {
	t.Helper()
	const readers = 16
	var calls atomic.Int32
	start, entered, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	ready := make(chan struct{}, readers)
	results := make(chan T, readers)
	work := func() T {
		if calls.Add(1) == 1 {
			close(entered)
		}
		<-release
		return want
	}
	for range readers {
		go func() {
			ready <- struct{}{}
			<-start
			results <- cached(work)
		}()
	}
	for range readers {
		<-ready
	}
	close(start)
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("lookup never started")
	}
	time.Sleep(50 * time.Millisecond)
	close(release)
	for range readers {
		select {
		case got := <-results:
			if got != want {
				t.Errorf("result = %v, want %v", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("concurrent caller failed to return")
		}
	}
	t.Logf("%d simultaneous readers: %d underlying network operations", readers, calls.Load())
	if n := calls.Load(); n != 1 {
		t.Fatalf("underlying operations = %d, want 1", n)
	}
}

func TestColdProbeCoalescesConcurrentReaders(t *testing.T) {
	key := "test\x00" + t.Name()
	probeMu.Lock()
	delete(probes, key)
	probeMu.Unlock()
	checkConcurrentColdLookup(t, 42, func(work func() int) int { return cachedProbe(key, work) })
	probeMu.Lock()
	defer probeMu.Unlock()
	if len(probes[key].hist) != 1 {
		t.Fatalf("same result counted %d times in history", len(probes[key].hist))
	}
}

func TestColdDNSCoalescesConcurrentReaders(t *testing.T) {
	host := t.Name() + ".invalid"
	resolveMu.Lock()
	delete(resolved, host)
	resolveMu.Unlock()
	checkConcurrentColdLookup(t, "192.0.2.10", func(work func() string) string {
		return resolveIPCachedWith(host, func(string) string { return work() })
	})
}

func TestColdProbeFailureShared(t *testing.T) {
	key := "test\x00" + t.Name()
	probeMu.Lock()
	delete(probes, key)
	probeMu.Unlock()
	checkConcurrentColdLookup(t, -1, func(work func() int) int { return cachedProbe(key, work) })
}

func TestColdProbeDoesNotBlockAnotherTarget(t *testing.T) {
	first, second := "test\x00"+t.Name()+"1", "test\x00"+t.Name()+"2"
	probeMu.Lock()
	delete(probes, first)
	delete(probes, second)
	probeMu.Unlock()
	entered, release := make(chan struct{}), make(chan struct{})
	finished := make(chan int, 1)
	go func() {
		finished <- cachedProbe(first, func() int { close(entered); <-release; return 10 })
	}()
	defer func() {
		close(release)
		select {
		case <-finished:
		case <-time.After(5 * time.Second):
			t.Error("first probe did not finish")
		}
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("first probe never started")
	}
	other := make(chan int, 1)
	go func() { other <- cachedProbe(second, func() int { return 20 }) }()
	select {
	case got := <-other:
		if got != 20 {
			t.Fatalf("other target = %d, want 20", got)
		}
	case <-time.After(time.Second):
		t.Fatal("different target blocked behind a cold probe")
	}
}

func TestColdDNSFailureShared(t *testing.T) {
	host := t.Name() + ".invalid"
	resolveMu.Lock()
	delete(resolved, host)
	resolveMu.Unlock()
	checkConcurrentColdLookup(t, "", func(work func() string) string {
		return resolveIPCachedWith(host, func(string) string { return work() })
	})
}
