package l3

import (
	"net"
	"sync"
)

// udpBudget belongs to a forwarder, so all of its listeners share a cap.
// Only new flows reserve slots. Ports on the same client share an IP quota.
type udpBudget struct {
	mu                   sync.Mutex
	total, perIP, active int
	clients              map[string]int
}

func (b *udpBudget) acquire(client net.Addr) bool {
	if b.total == 0 && b.perIP == 0 {
		return true
	}
	host, _, err := net.SplitHostPort(client.String())
	if err != nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.total > 0 && b.active >= b.total || b.perIP > 0 && b.clients[host] >= b.perIP {
		return false
	}
	if b.perIP > 0 {
		if b.clients == nil {
			b.clients = make(map[string]int)
		}
		b.clients[host]++
	}
	b.active++
	return true
}
func (b *udpBudget) release(client net.Addr) {
	if b.total == 0 && b.perIP == 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.active--
	if b.perIP > 0 {
		host, _, _ := net.SplitHostPort(client.String())
		b.clients[host]--
		if b.clients[host] == 0 {
			delete(b.clients, host)
		}
	}
}
