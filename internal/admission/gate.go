// Package admission limits work before authentication. The prototype and
// Camouflage ship independently and keep this small gate local to each module.
package admission

import (
	"net"
	"net/netip"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

type source struct {
	starts  *rate.Limiter
	pending int
	last    time.Time
}

type Gate struct {
	mu     sync.Mutex
	total  int
	starts *rate.Limiter
	hosts  map[netip.Addr]*source
	sweep  time.Time
}

// Enter never waits for a token. The caller must release before serving traffic.
func (g *Gate) Enter(addr net.Addr) (func(), bool) {
	var ip netip.Addr
	switch a := addr.(type) {
	case *net.TCPAddr:
		ip = a.AddrPort().Addr()
	case *net.UDPAddr:
		ip = a.AddrPort().Addr()
	default:
		ap, err := netip.ParseAddrPort(addr.String())
		if err != nil {
			return nil, false
		}
		ip = ap.Addr()
	}
	return g.enter(ip.Unmap(), time.Now())
}

func (g *Gate) enter(ip netip.Addr, now time.Time) (func(), bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.total >= 256 {
		return nil, false
	}
	if g.hosts == nil {
		g.hosts = make(map[netip.Addr]*source)
		g.starts = rate.NewLimiter(512, 512)
	}
	if !now.Before(g.sweep) {
		for k, h := range g.hosts {
			if h.pending == 0 && now.Sub(h.last) >= 4*time.Second {
				delete(g.hosts, k)
			}
		}
		g.sweep = now.Add(time.Second)
	}
	h := g.hosts[ip]
	if h == nil {
		// Charge the global budget before creating state for a new address.
		if !g.starts.AllowN(now, 1) {
			return nil, false
		}
		h = &source{starts: rate.NewLimiter(128, 256)}
		g.hosts[ip] = h
		h.starts.AllowN(now, 1)
	} else if h.pending >= 128 || !h.starts.AllowN(now, 1) || !g.starts.AllowN(now, 1) {
		return nil, false
	}
	h.last = now
	h.pending++
	g.total++
	return sync.OnceFunc(func() {
		g.mu.Lock()
		h.pending--
		g.total--
		g.mu.Unlock()
	}), true
}
