package pool

import (
	"testing"
	"time"
)

func TestWakeReplacesOnlyClosedPipe(t *testing.T) {
	np := &NodePool{Alias: "wake", label: "tcp", minConnections: 2, maxConnections: 2, dialer: fakeDialer, lifecycle: NewLifecyclePolicy("wake-test"), shutdown: make(chan struct{}), wake: make(chan struct{}, 1)}
	live := selectionSession(t)
	lost := selectionSession(t)
	np.sessions = []*YamuxSession{live, lost}
	go np.watchClose(lost.session)
	lost.Close()
	select {
	case <-np.wake:
	case <-time.After(time.Second):
		t.Fatal("no wakeup")
	}
	np.replaceClosed()
	np.replaceClosed()
	waitReplenish(t, np)
	np.mu.Lock()
	defer np.mu.Unlock()
	if len(np.sessions) != 2 || np.sessions[0] != live || np.sessions[1] == lost || np.sessions[1].IsClosed() {
		t.Fatal("wrong replacement")
	}
	close(np.shutdown)
}
func TestShutdownSuppressesRefill(t *testing.T) {
	np := &NodePool{minConnections: 1, shutdown: make(chan struct{})}
	close(np.shutdown)
	np.replaceClosed()
	if np.dialing.Load() != 0 {
		t.Fatal("dial after shutdown")
	}
}

func TestClosedPipeDoesNotBlockAdmissionAtCapacity(t *testing.T) {
	old := selectionSession(t)
	old.Close()
	np := &NodePool{Alias: "full", label: "udp", minConnections: 1, maxConnections: 1, dialer: fakeDialer, lifecycle: NewLifecyclePolicy("full"), shutdown: make(chan struct{}), sessions: []*YamuxSession{old}}
	defer np.cleanup()
	if !np.dialOne() || len(np.sessions) != 1 || np.sessions[0] == old || np.sessions[0].IsClosed() {
		t.Fatal("closed pipe blocked its replacement")
	}
}
