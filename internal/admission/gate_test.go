package admission

import (
	"net"
	"net/netip"
	"testing"
	"time"
)

func TestSharedIP(t *testing.T) {
	var g Gate
	var releases []func()
	for i := 0; i < 128; i++ {
		f, ok := g.Enter(&net.TCPAddr{IP: net.ParseIP("192.0.2.1"), Port: 1000 + i})
		if !ok {
			t.Fatalf("shared IP rejected at %d", i)
		}
		releases = append(releases, f)
	}
	if _, ok := g.Enter(&net.UDPAddr{IP: net.IP{192, 0, 2, 1}}); ok {
		t.Fatal("mapped address escaped limit")
	}
	other, ok := g.Enter(&net.TCPAddr{IP: net.ParseIP("2001:db8::1")})
	if !ok {
		t.Fatal("unrelated address refused")
	}
	other()
	for _, f := range releases {
		f()
		f()
	}
	if g.total != 0 {
		t.Fatal("slot leak")
	}
}

func TestRateRecovery(t *testing.T) {
	var g Gate
	now := time.Now()
	ip := netip.MustParseAddr("192.0.2.1")
	for i := 0; i < 256; i++ {
		f, ok := g.enter(ip, now)
		if !ok {
			t.Fatal(i)
		}
		f()
	}
	if _, ok := g.enter(ip, now); ok {
		t.Fatal("burst not bounded")
	}
	f, ok := g.enter(ip, now.Add(time.Second))
	if !ok {
		t.Fatal("rate did not recover")
	}
	f()
	for i := 0; i < 511; i++ {
		ip = ip.Next()
		release, ok := g.enter(ip, now.Add(time.Second))
		if !ok {
			t.Fatal(i)
		}
		release()
	}
	if _, ok := g.enter(ip.Next(), now.Add(time.Second)); ok {
		t.Fatal("global rate exceeded")
	}
	f, ok = g.enter(ip.Next(), now.Add(6*time.Second))
	if !ok || len(g.hosts) != 1 {
		t.Fatal("stale addresses retained")
	}
	f()
}
