package protocol

import (
	"net"
	"strings"
	"testing"
)

func TestPeerRejectsUntrusted(t *testing.T) {
	for _, key := range []string{"", "short", strings.Repeat("z", 64)} {
		t.Setenv("SOBER_TUNNEL_KEY", key)
		if _, err := PeerTLS(true); err == nil {
			t.Fatal("accepted invalid secret")
		}
	}
	t.Setenv("SOBER_TUNNEL_KEY", strings.Repeat("a", 64))
	server, err := PeerTLS(true)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"plaintext", "wrong-key", "missing-certificate"} {
		t.Run(mode, func(t *testing.T) {
			if mode == "wrong-key" {
				t.Setenv("SOBER_TUNNEL_KEY", strings.Repeat("b", 64))
			}
			client, err := PeerTLS(false)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "missing-certificate" {
				client.Certificates = nil
			}
			a, b := net.Pipe()
			defer b.Close()
			done := make(chan error, 1)
			go func() {
				_, err := Authenticate(a, server, true)
				a.Close()
				done <- err
			}()
			if mode == "plaintext" {
				b.Write([]byte("plain"))
			} else if _, err := Authenticate(b, client, false); err == nil {
				t.Error("client accepted invalid session")
			}
			b.Close()
			if err := <-done; err == nil {
				t.Error("server accepted untrusted peer")
			}
		})
	}
}
