package l3

import (
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"testing"
)

func TestUDPBudgetSharesAcrossPorts(t *testing.T) {
	b := udpBudget{total: 2, perIP: 1}
	addr := func(ip string, p int) net.Addr { return &net.UDPAddr{IP: net.ParseIP(ip), Port: p} }
	a, c, d := addr("192.0.2.1", 20), addr("2001:db8::1", 30), addr("192.0.2.2", 40)
	if !b.acquire(a) || b.acquire(addr("192.0.2.1", 55)) || !b.acquire(c) || b.acquire(d) {
		t.Fatal("incorrect admission")
	}
	b.release(a)
	if !b.acquire(d) {
		t.Fatal("slot not released")
	}
	b.release(c)
	b.release(d)
	if len(b.clients) != 0 || b.active != 0 {
		t.Fatal("client slots leaked")
	}
}
func TestUDPBudgetConcurrent(t *testing.T) {
	b := udpBudget{total: 8, perIP: 4}
	var wg sync.WaitGroup
	var granted atomic.Int32
	for i := 1; i <= 64; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if b.acquire(&net.UDPAddr{IP: net.ParseIP(fmt.Sprintf("192.0.2.%d", i)), Port: i}) {
				granted.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if granted.Load() != 8 {
		t.Fatal(granted.Load())
	}
}
