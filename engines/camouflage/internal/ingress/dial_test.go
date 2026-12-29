package ingress

import (
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/config"
	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/internal/mimic"
	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/internal/securestream"
	"github.com/hashicorp/yamux"
)

// TestClientMimicForTypes locks the endpoint-type → client-mimic mapping, including
// the implicit-TLS aliases (smtps/imaps reuse the plain TLS client) and the
// STARTTLS mail mimics.
func TestClientMimicForTypes(t *testing.T) {
	cases := map[string]string{
		"ssh":   "ssh",
		"tls":   "tls",
		"smtps": "tls",  // implicit TLS
		"imaps": "tls",  // implicit TLS
		"smtp":  "smtp", // STARTTLS
		"imap":  "imap", // STARTTLS
		"":      "ssh",  // default
	}
	for mimicType, wantName := range cases {
		m := clientMimicFor(config.Endpoint{Mimic: mimicType}, "tok")
		if m.Name() != wantName {
			t.Errorf("clientMimicFor(%q).Name() = %q, want %q", mimicType, m.Name(), wantName)
		}
	}
}

// A successful manual probe needs just the one readiness ping response.
type probeResponseCounter struct {
	net.Conn
	bytes atomic.Int64
}

func (c *probeResponseCounter) Write(p []byte) (int, error) {
	c.bytes.Add(int64(len(p)))
	return c.Conn.Write(p)
}

// TestProbeEndpoint drives ProbeEndpoint against an in-process SSH-mimic egress and
// verifies it reports a positive round-trip latency (proves the full path:
// TCP + mimic handshake + yamux ping).
func TestProbeEndpoint(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	const token = "probe-secret-token"
	wire := make(chan int64, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		sm := &mimic.SSHMimic{Token: token, Filter: securestream.NewReplayFilter(0)}
		authed, _, err := sm.Accept(conn)
		if err != nil {
			return
		}
		counter := &probeResponseCounter{Conn: authed}
		sess, err := yamux.Server(counter, hubYamuxConfig())
		if err != nil {
			authed.Close()
			return
		}
		_, _ = sess.AcceptStream() // block until the probe closes
		sess.Close()
		wire <- counter.bytes.Load()
	}()

	ep := config.Endpoint{Target: ln.Addr().String(), Mimic: "ssh"}
	rtt, err := ProbeEndpoint(ep, token)
	if err != nil {
		t.Fatalf("ProbeEndpoint: %v", err)
	}
	// A local round trip can be below the platform clock's resolution.
	if rtt < 0 {
		t.Fatalf("rtt = %v, want >= 0", rtt)
	}
	// A Yamux Ping response is one 12-byte header with no payload. No
	// streams are opened here, and automatic Yamux keepalive is disabled.
	select {
	case n := <-wire:
		t.Logf("manual endpoint diagnostic: %d plaintext response bytes", n)
		if n != 12 {
			t.Fatalf("received %d response bytes, want one 12-byte Ping response", n)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("probe did not release its session")
	}
}

// TestProbeEndpointWrongTokenFails: a bad token must not report a healthy pipe.
func TestProbeEndpointWrongToken(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		sm := &mimic.SSHMimic{Token: "server-token", Filter: securestream.NewReplayFilter(0)}
		if _, replay, err := sm.Accept(conn); err != nil && replay != nil {
			replay.Close() // no decoy configured; just drop
		}
	}()

	ep := config.Endpoint{Target: ln.Addr().String(), Mimic: "ssh"}
	if _, err := ProbeEndpoint(ep, "client-wrong-token"); err == nil {
		t.Fatal("ProbeEndpoint should fail with a wrong token")
	}
}

// TestEndpointPickerAlwaysValid checks the Chaos-Mesh weighted primary pick (the
// first entry of attemptOrder): a single endpoint is returned as-is, and with several
// endpoints every primary pick is a real configured endpoint that appears over time.
func TestEndpointPickerAlwaysValid(t *testing.T) {
	single := config.ForeignNode{Endpoints: []config.Endpoint{{Target: "1.2.3.4:22", Mimic: "ssh"}}}
	d := newEndpointDialer(single)
	if got := d.attemptOrder(); len(got) != 1 || got[0].Mimic != "ssh" {
		t.Fatalf("single-endpoint order = %+v", got)
	}

	multi := config.ForeignNode{Endpoints: []config.Endpoint{
		{Target: "1.2.3.4:22", Mimic: "ssh"},
		{Target: "1.2.3.4:443", Mimic: "tls"},
		{Target: "1.2.3.4:993", Mimic: "imaps"},
	}}
	d = newEndpointDialer(multi)
	if len(d.weights) != 3 {
		t.Fatalf("weights len = %d, want 3", len(d.weights))
	}
	valid := map[string]bool{"ssh": true, "tls": true, "imaps": true}
	seen := map[string]int{}
	for i := 0; i < 300; i++ {
		ep := d.attemptOrder()[0] // the weighted primary pick
		if !valid[ep.Mimic] {
			t.Fatalf("primary pick returned an unknown endpoint: %+v", ep)
		}
		seen[ep.Mimic]++
	}
	if len(seen) != 3 {
		t.Fatalf("expected all 3 endpoints to be primary-picked, saw %v", seen)
	}
}
