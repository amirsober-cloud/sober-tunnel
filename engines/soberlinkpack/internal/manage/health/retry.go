package health

import "time"

// Watchdog tuning.
const (
	wdInterval  = 25 * time.Second // how often to check
	wdThreshold = 2                // consecutive unhealthy checks before acting
	wdCooldown  = 3 * time.Minute  // minimum time between restarts of one tunnel
)

// A confirmed drop first gets a transport reconnect. Only fresh failures
// after its grace period may escalate to a service restart.
type retryPlan struct {
	failures, attempts  int
	soft                bool
	verifyAfter         time.Time
	until, healthySince time.Time
}
type retryStep int

const (
	waitForPeer retryStep = iota
	reconnectTransport
	restartUnit
)

func (p *retryPlan) healthy(now time.Time) {
	p.failures = 0
	p.soft = false
	if p.healthySince.IsZero() {
		p.healthySince = now
		p.verifyAfter = time.Time{}
	}
	if now.Sub(p.healthySince) >= wdCooldown {
		*p = retryPlan{healthySince: p.healthySince}
	}
}
func (p *retryPlan) failed(now time.Time, canReconnect bool) retryStep {
	p.healthySince = time.Time{}
	if now.Before(p.until) {
		return waitForPeer
	}
	p.failures++
	if p.failures < wdThreshold {
		return waitForPeer
	}
	p.failures = 0
	if canReconnect && !p.soft {
		p.soft = true
		p.until = now.Add(50 * time.Second)
		return reconnectTransport
	}
	p.soft = false
	p.until = now.Add(wdCooldown << min(p.attempts, 3))
	p.attempts++
	return restartUnit
}
