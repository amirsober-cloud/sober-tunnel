package security

import (
	"bytes"
	"fmt"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestModesAndExpiry(t *testing.T) {
	now := time.Now()
	k := Source("[::ffff:192.0.2.1]:333", "[::]:9000", "tcp").k
	if k.ip.String() != "192.0.2.1" {
		t.Fatal(k)
	}
	for _, mode := range []string{"monitor", "throttle", "block"} {
		g := guard{mode: mode}
		for i := 0; i < threshold; i++ {
			if g.limited(k, now) {
				t.Fatal("premature limit")
			}
			g.fail(k, now)
		}
		if g.limited(k, now) != (mode != "monitor") {
			t.Fatal(mode)
		}
		other := k
		other.port++
		if g.limited(other, now) {
			t.Fatal("other listener blocked")
		}
		later := now.Add(time.Second)
		if g.limited(k, later) != (mode == "block") {
			t.Fatal(mode)
		}
		if mode == "throttle" && !g.limited(k, later) {
			t.Fatal("parallel retry admitted")
		}
		if g.limited(k, now.Add(window)) {
			t.Fatal("block extended")
		}
	}
}

func TestBoundedFailures(t *testing.T) {
	var g guard
	now := time.Now()
	k := key{ip: netip.MustParseAddr("2001:db8::1")}
	for i := 0; i < maxEntries+100; i++ {
		g.fail(k, now)
		k.ip = k.ip.Next()
	}
	if len(g.entries) != maxEntries {
		t.Fatal(len(g.entries))
	}
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Go(func() { g.fail(k, now.Add(2*window)) })
	}
	wg.Wait()
	if len(g.entries) != 1 || g.entries[k].count != 100 {
		t.Fatal("bad expiry or dropped updates")
	}
}

func TestOnlyValidatedFields(t *testing.T) {
	var buf bytes.Buffer
	previous := output.Writer()
	output.SetOutput(&buf)
	defer output.SetOutput(previous)
	for _, ip := range []string{"invalid", "192.0.2.2:1\nsecret"} {
		Source(ip, "127.0.0.1:42", "tcp").Failed()
	}
	Source("192.0.2.2:1", "127.0.0.1:42", "secret").Failed()
	p := Source("[2001:db8::2]:1", "127.0.0.1:42", "tcp")
	p.Failed()
	p.Replay()
	if strings.Contains(buf.String(), "secret") || strings.Count(buf.String(), "\n") != 2 {
		t.Fatal("invalid log fields")
	}
	for _, event := range []string{"auth_failed", "replay_detected"} {
		if !strings.Contains(buf.String(), fmt.Sprintf("sober_security event=%s src_ip=2001:db8::2 local_port=42 realm=tcp\n", event)) {
			t.Fatal("event format")
		}
	}
}
