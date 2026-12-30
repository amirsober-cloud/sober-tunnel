package ingress

import (
	"bytes"
	"io"
	"net"
	"testing"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/internal/tunproto"
)

// The egress must not be mistaken for a successful destination until it sends
// the explicit result. Even server-first bytes remain intact after that result.
func TestConfirmedSOCKSWaitsForDestination(t *testing.T) {
	local, app := net.Pipe()
	stream, peer := net.Pipe()
	defer app.Close()
	defer peer.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer local.Close()
		defer stream.Close()
		handleConfirmedTCPConnect(local, stream, "192.0.2.1:80", 300*time.Millisecond)
	}()
	_ = peer.SetDeadline(time.Now().Add(time.Second))
	kind, err := tunproto.ReadStreamType(peer)
	if err != nil || kind != tunproto.StreamTCPConfirmed {
		t.Fatalf("kind=%d err=%v", kind, err)
	}
	target, err := tunproto.ReadTCPTarget(peer)
	if err != nil || target != "192.0.2.1:80" {
		t.Fatalf("target=%q err=%v", target, err)
	}
	_ = app.SetReadDeadline(time.Now().Add(40 * time.Millisecond))
	var one [1]byte
	if n, err := app.Read(one[:]); n != 0 || err == nil {
		t.Fatalf("premature SOCKS reply: %d %v", n, err)
	}
	_ = app.SetDeadline(time.Now().Add(time.Second))
	if err := tunproto.WriteTCPConfirmation(peer, true); err != nil {
		t.Fatal(err)
	}
	var reply [10]byte
	if _, err := io.ReadFull(app, reply[:]); err != nil || reply[1] != repSuccess {
		t.Fatalf("reply=%x err=%v", reply, err)
	}
	// The absolute confirmation deadline has now elapsed; it must not
	// terminate the established stream.
	time.Sleep(350 * time.Millisecond)
	payload := []byte{0, 1, 2, 3, 4}
	go peer.Write(payload)
	got := make([]byte, len(payload))
	if _, err := io.ReadFull(app, got); err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("payload=%x err=%v", got, err)
	}
	app.Close()
	peer.Close()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("relay stuck")
	}
}

func TestConfirmedSOCKSFailureNeverReportsSuccess(t *testing.T) {
	cases := []string{"refused", "malformed", "eof", "timeout"}
	for _, scenario := range cases {
		t.Run(scenario, func(t *testing.T) {
			local, app := net.Pipe()
			stream, peer := net.Pipe()
			defer app.Close()
			defer peer.Close()
			done := make(chan struct{})
			go func() {
				defer close(done)
				defer stream.Close()
				defer local.Close()
				handleConfirmedTCPConnect(local, stream, "192.0.2.1:80", 100*time.Millisecond)
			}()
			_ = peer.SetDeadline(time.Now().Add(time.Second))
			_ = app.SetDeadline(time.Now().Add(time.Second))
			if kind, err := tunproto.ReadStreamType(peer); err != nil || kind != tunproto.StreamTCPConfirmed {
				t.Fatalf("kind=%d err=%v", kind, err)
			}
			if _, err := tunproto.ReadTCPTarget(peer); err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "refused":
				if err := tunproto.WriteTCPConfirmation(peer, false); err != nil {
					t.Fatal(err)
				}
			case "malformed":
				if _, err := peer.Write([]byte{0xff}); err != nil {
					t.Fatal(err)
				}
			case "eof":
				peer.Close()
			}
			var reply [10]byte
			if _, err := io.ReadFull(app, reply[:]); err != nil || reply[1] != repGeneralFailure {
				t.Fatalf("reply=%x err=%v", reply, err)
			}
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("failure leaked handler")
			}
		})
	}
}
