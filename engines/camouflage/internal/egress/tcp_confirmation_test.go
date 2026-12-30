package egress

import (
	"io"
	"net"
	"testing"
	"time"

	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/internal/tunproto"
)

func TestTCPConfirmationEgressOrdering(t *testing.T) {
	cases := []bool{false, true}
	for _, success := range cases {
		a, b := net.Pipe()
		backend, remote := net.Pipe()
		release := make(chan struct{})
		done := make(chan struct{})
		go func() {
			defer close(done)
			defer b.Close()
			kind, err := tunproto.ReadStreamType(b)
			if err != nil || kind != tunproto.StreamTCPConfirmed {
				return
			}
			handleTCPStreamWithConfirmation(b, true, func(target string) (net.Conn, error) {
				<-release
				if !success {
					return nil, errBlockedTarget
				}
				return remote, nil
			})
		}()
		_ = a.SetDeadline(time.Now().Add(time.Second))
		if err := tunproto.WriteConfirmedTCPHeader(a, "192.0.2.1:80"); err != nil {
			t.Fatal(err)
		}
		_ = a.SetReadDeadline(time.Now().Add(40 * time.Millisecond))
		var one [1]byte
		if n, e := a.Read(one[:]); n != 0 || e == nil {
			t.Fatalf("premature status %d %v", n, e)
		}
		close(release)
		_ = a.SetDeadline(time.Now().Add(time.Second))
		err := tunproto.ReadTCPConfirmation(a)
		if success != (err == nil) {
			t.Fatalf("success=%v err=%v", success, err)
		}
		if success {
			go backend.Write([]byte{0, 1, 2})
			var got [3]byte
			if _, err := io.ReadFull(a, got[:]); err != nil || got != [3]byte{0, 1, 2} {
				t.Fatalf("payload %x %v", got, err)
			}
		}
		a.Close()
		backend.Close()
		remote.Close()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("egress handler stuck")
		}
	}
}
