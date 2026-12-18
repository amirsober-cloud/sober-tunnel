// Package security records only classified authentication failures.
// Callers supply socket addresses, never HTTP forwarding headers or secrets.
package security

import (
	"log"
	"net/netip"
	"os"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

const (
	threshold  = 10
	window     = time.Minute
	maxEntries = 4096
)

type key struct {
	ip    netip.Addr
	port  uint16
	realm string
}
type attempts struct {
	count   int
	expires time.Time
	retry   time.Time
}
type guard struct {
	mu      sync.Mutex
	entries map[key]attempts
	sweep   time.Time
	mode    string
}

var policy = guard{mode: os.Getenv("SOBER_AUTH_MODE")}
var output = log.New(os.Stderr, "", log.Ldate|log.Ltime|log.LUTC)
var events = rate.NewLimiter(50, 100)

// Peer scopes failures to an exact source IP, local port and protocol.
type Peer struct{ k key }

func Source(remote, local, realm string) Peer {
	r, err := netip.ParseAddrPort(remote)
	if err != nil {
		return Peer{}
	}
	l, err := netip.ParseAddrPort(local)
	if err != nil {
		return Peer{}
	}
	switch realm {
	case "tcp", "tcpmux", "udp-control", "quic", "kcp", "ws", "camouflage", "prototype":
	default:
		return Peer{}
	}
	return Peer{key{r.Addr().Unmap().WithZone(""), l.Port(), realm}}
}

func (p Peer) record(event string) {
	if p.k.ip.IsValid() && events.Allow() {
		output.Printf("sober_security event=%s src_ip=%s local_port=%d realm=%s", event, p.k.ip, p.k.port, p.k.realm)
	}
}
func (p Peer) Replay()     { p.record("replay_detected") }
func (p Peer) Unverified() { p.record("unverified_peer") }
func (p Peer) Failed() {
	if !p.k.ip.IsValid() {
		return
	}
	n := policy.fail(p.k, time.Now())
	if n <= threshold {
		p.record("auth_failed")
	}
	if n == threshold {
		switch policy.mode {
		case "block":
			p.record("temporary_block")
		case "throttle":
			p.record("auth_throttled")
		default:
			p.record("failure_threshold")
		}
	}
}

func (g *guard) fail(k key, now time.Time) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.entries == nil {
		g.entries = make(map[key]attempts)
	}
	if !now.Before(g.sweep) {
		for k, a := range g.entries {
			if !now.Before(a.expires) {
				delete(g.entries, k)
			}
		}
		g.sweep = now.Add(5 * time.Second)
	}
	a, ok := g.entries[k]
	if !ok && len(g.entries) >= maxEntries {
		return 0
	}
	if !now.Before(a.expires) {
		a = attempts{expires: now.Add(window)}
	}
	a.count++
	if a.count == threshold {
		a.expires = now.Add(window)
		a.retry = now.Add(time.Second)
	}
	g.entries[k] = a
	return a.count
}

func (p Peer) Limited() bool { return policy.limited(p.k, time.Now()) }
func (g *guard) limited(k key, now time.Time) bool {
	if g.mode != "block" && g.mode != "throttle" {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	a, ok := g.entries[k]
	if !ok {
		return false
	}
	if !now.Before(a.expires) {
		delete(g.entries, k)
		return false
	}
	if a.count < threshold {
		return false
	}
	if g.mode == "block" || now.Before(a.retry) {
		return true
	}
	a.retry = now.Add(time.Second)
	g.entries[k] = a
	return false
}
