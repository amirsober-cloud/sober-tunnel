package pool

import (
	"net"
	"slices"
	"sync"
	"time"

	"github.com/hashicorp/yamux"
)

var tcpSockets sync.Map // *yamux.Session -> sampleReader

// TrackTCP hands the winning dial's raw socket to NewYamuxSession.
// It does not wrap the connection or take ownership of it.
func TrackTCP(session *yamux.Session, conn *net.TCPConn) {
	if read := tcpReader(conn); read != nil {
		tcpSockets.Store(session, read)
	}
}

type tcpSample struct{ sent, retrans, rttUS, variationUS uint32 }
type sampleReader func() (tcpSample, bool)

type tcpQuality struct {
	read                                  sampleReader
	last                                  tcpSample
	initialized, weak, retired, successor bool
	bad, good                             int
	attempts                              int
	// Passive telemetry uses the very same samples as the existing quality policy.
	rttAt, retransAt          time.Time
	rttUS, variationUS        uint32
	retransSent, retransCount uint64
}

// Judge only substantial outbound samples. Missing counters, a reset or
// an idle interval cannot establish loss or recovery.
func (q *tcpQuality) observe() {
	if q.read == nil {
		return
	}
	sample, ok := q.read()
	prev, valid := q.last, q.initialized
	q.last, q.initialized = sample, ok
	// RTT is the kernel's smoothed carrier RTT and variation, not application
	// latency. Only refresh on outbound progress; stale/idle data is unknown.
	if !ok || !valid || sample.sent < prev.sent || sample.retrans < prev.retrans {
		q.rttAt, q.retransAt = time.Time{}, time.Time{}
	} else if sample.sent > prev.sent && sample.rttUS > 0 {
		q.rttAt = time.Now()
		q.rttUS, q.variationUS = sample.rttUS, sample.variationUS
	}
	q.retransAt = time.Time{}
	if !ok || !valid || sample.sent < prev.sent || sample.retrans < prev.retrans || sample.sent-prev.sent < 128 {
		q.bad, q.good = 0, 0
		if !ok {
			q.weak = false
		}
		return
	}
	sent, retries := uint64(sample.sent-prev.sent), uint64(sample.retrans-prev.retrans)
	q.retransAt = time.Now()
	q.retransSent, q.retransCount = sent, retries
	switch {
	case retries*100 >= sent*10:
		q.good = 0
		q.bad = min(3, q.bad+1)
		if q.bad >= 2 {
			q.weak = true
		}
	case retries*100 <= sent*2:
		q.bad = 0
		q.good = min(2, q.good+1)
		if q.good == 2 {
			q.weak = false
			q.attempts = 0
		}
	default:
		q.bad, q.good = 0, 0
	}
}

// The endpoint dialer already required a successful Yamux round trip.
// Also reject a candidate that retransmitted during setup.
func (q *tcpQuality) confirmed() bool {
	if q.read == nil {
		return false
	}
	q.observe()
	return q.initialized && q.last.sent > 0 && q.last.retrans == 0
}

type replacementPolicy struct {
	next     time.Time
	attempts int
}

// Called with np.mu held. Limit each degraded session to two attempts
// and the pool to three until recovery or a proven healthy successor.
func (np *NodePool) checkTCPQuality(now time.Time) {
	if np.label != "tcp" {
		return
	}
	var target *YamuxSession
	for _, s := range np.sessions {
		if !s.IsActive() || s.IsClosed() {
			continue
		}
		q := &s.quality
		wasWeak := q.weak
		q.observe()
		if q.good == 2 && (wasWeak || q.successor) {
			q.successor = false
			np.replacement.attempts = 0
		}
		if target == nil && q.bad == 3 && q.attempts < 2 {
			target = s
		}
	}
	if target == nil || np.stopped() || np.dialing.Load() != 0 || now.Before(np.replacement.next) ||
		np.replacement.attempts >= 3 || !np.hasReplacementRoom() {
		return
	}
	target.quality.attempts++
	np.replacement.attempts++
	np.replacement.next = now.Add(2 * time.Minute)
	np.dialing.Add(1)
	go func() {
		defer np.dialing.Add(-1)
		if np.gate.acquire(np.shutdown) {
			np.gate.release(np.dialFor(target))
		}
	}()
}

// Called under the admission lock. Reserve the old slot until all its
// existing streams have finished, even when the pool needs capacity.
func (np *NodePool) swapReady(old, fresh *YamuxSession) bool {
	if !slices.Contains(np.sessions, old) || !old.IsActive() || old.IsClosed() ||
		!old.quality.weak || old.quality.bad != 3 || fresh.IsClosed() ||
		!np.hasReplacementRoom() {
		return false
	}
	fresh.quality.successor = true
	old.quality.retired = true
	old.SetDraining()
	return true
}

// Check before dialing and again under the admission lock. Count all
// drainers against the extra slots, including lifecycle retirements.
func (np *NodePool) hasReplacementRoom() bool {
	active := np.activeCountLocked()
	draining := len(np.sessions) - active
	return active >= np.minConnections && active <= np.maxConnections &&
		draining < (maxTotalFactor-1)*np.maxConnections &&
		len(np.sessions) < maxTotalFactor*np.maxConnections
}

// Only quality replacement defers idle expiry and capacity eviction.
// Check reservations first so an open completing between reads is counted.
func (s *YamuxSession) protectedDrain() bool {
	return s.quality.retired && s.IsDraining() && !s.IsClosed() &&
		(s.pendingOpens.Load() > 0 || s.session.NumStreams() > 0)
}
