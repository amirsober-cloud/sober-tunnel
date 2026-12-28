package pool

import (
	"sync"
	"testing"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/config"
)

func waitForWaiters(t *testing.T, np *NodePool, n int) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for {
		np.mu.RLock()
		count := np.waitingStreams
		np.mu.RUnlock()
		if count == n {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("waiters %d, want %d", count, n)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestTCPStreamWaitsForNormalWatchdogRefill(t *testing.T) {
	hm := NewHubManager()
	defer hm.Close()
	hm.RegisterNode(config.ForeignNode{Alias: "wake", MinConnections: 1, MaxConnections: 1, BandwidthLimitMbps: Unlimited}, fakeDialer)
	p, _ := hm.lookup("wake")
	deadline := time.Now().Add(4 * time.Second)
	for p.tcp.stats().ActiveConns == 0 {
		if time.Now().After(deadline) {
			t.Fatal("TCP warmup failed")
		}
		time.Sleep(time.Millisecond)
	}
	p.tcp.mu.RLock()
	old := p.tcp.sessions[0]
	p.tcp.mu.RUnlock()
	old.Close()
	began := time.Now()
	stream, err := hm.GetStreamTCP("wake")
	if err != nil {
		t.Fatalf("refilling pool rejected a new TCP stream: %v", err)
	}
	defer stream.Close()
	if stream.(*monitoredStream).parent == old {
		t.Fatal("opened on a closed session")
	}
	elapsed := time.Since(began)
	if elapsed < time.Second || elapsed > streamRefillWait+time.Second {
		t.Fatalf("unexpected refill wait: %s", elapsed)
	}
	view := hm.QualitySnapshot("wake", time.Now())
	if view.TCP.AdmissionOK != 1 || view.TCP.Recoveries != 1 || view.TCP.LastRecoveryMS == nil || *view.TCP.LastRecoveryMS < 1000 {
		t.Fatalf("normal watchdog recovery missing from telemetry: %+v", view.TCP)
	}
}

func TestRefillWaitBoundAndShutdown(t *testing.T) {
	np := &NodePool{minConnections: 1, streamReady: make(chan struct{}), shutdown: make(chan struct{})}
	start := time.Now()
	if _, err := np.getStream(50 * time.Millisecond); err == nil {
		t.Fatal("empty pool reported success")
	}
	if elapsed := time.Since(start); elapsed < 40*time.Millisecond || elapsed > time.Second {
		t.Fatalf("wait not bounded: %s", elapsed)
	}
	var wg sync.WaitGroup
	for range maxRefillWaiters {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := np.getStream(time.Second * 4); err == nil {
				t.Error("empty pool reported success")
			}
		}()
	}
	waitForWaiters(t, np, maxRefillWaiters)
	start = time.Now()
	if _, err := np.getStream(time.Second * 4); err == nil {
		t.Fatal("excess request admitted")
	}
	if time.Since(start) > 200*time.Millisecond {
		t.Fatal("request beyond wait limit was queued")
	}
	close(np.shutdown)
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("shutdown left waiters blocked")
	}
	waitForWaiters(t, np, 0)
}
