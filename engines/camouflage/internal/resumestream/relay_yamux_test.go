package resumestream

import (
	"io"
	"net"
	"testing"
	"time"

	"github.com/hashicorp/yamux"
)

func rawYamuxPair(t *testing.T) (*yamux.Stream, *yamux.Stream) {
	t.Helper()
	a, b := net.Pipe()
	srv, err := yamux.Server(a, yamux.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	cli, err := yamux.Client(b, yamux.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cli.Close() })
	client, err := cli.OpenStream()
	if err != nil {
		t.Fatal(err)
	}
	peer, err := srv.AcceptStream()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close(); peer.Close() })
	client.SetDeadline(time.Now().Add(2 * time.Second))
	peer.SetDeadline(time.Now().Add(2 * time.Second))
	return client, peer
}

func tcpPair(t *testing.T) (*net.TCPConn, *net.TCPConn) {
	t.Helper()
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	a, err := net.DialTCP("tcp4", nil, ln.Addr().(*net.TCPAddr))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	b, err := ln.AcceptTCP()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	a.SetDeadline(time.Now().Add(2 * time.Second))
	b.SetDeadline(time.Now().Add(2 * time.Second))
	return a, b
}

// The egress side uses ordinary TCP and a native Yamux stream.
func TestRelayYamuxPreservesReplyAfterBackendFIN(t *testing.T) {
	client, peer := rawYamuxPair(t)
	app, backend := tcpPair(t)
	done := make(chan struct{})
	go func() { defer close(done); defer peer.Close(); defer backend.Close(); Relay(backend, peer) }()
	errs := make(chan error, 1)
	go func() {
		req, err := io.ReadAll(app)
		if err == nil && string(req) == "request" {
			_, err = app.Write([]byte("reply"))
			if err == nil {
				err = app.CloseWrite()
			}
		} else if err == nil {
			err = io.ErrUnexpectedEOF
		}
		errs <- err
	}()
	if _, err := client.Write([]byte("request")); err != nil {
		t.Fatal(err)
	}
	if err := client.Close(); err != nil {
		t.Fatal(err)
	} // pinned Yamux Close sends FIN, not RST
	reply, err := io.ReadAll(client)
	if err != nil || string(reply) != "reply" {
		t.Fatalf("reply after Yamux FIN: %q, %v", reply, err)
	}
	if err := <-errs; err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("relay did not finish")
	}
}

// A server can also finish sending first and keep reading. Its FIN must
// reach the mux peer while the reverse copy is still waiting for data.
func TestRelayYamuxPropagatesBackendFINBeforeClientCompletes(t *testing.T) {
	client, peer := rawYamuxPair(t)
	app, backend := tcpPair(t)
	done := make(chan struct{})
	go func() { defer close(done); defer peer.Close(); defer backend.Close(); Relay(backend, peer) }()
	if _, err := app.Write([]byte("challenge")); err != nil {
		t.Fatal(err)
	}
	if err := app.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	challenge, err := io.ReadAll(client)
	if err != nil || string(challenge) != "challenge" {
		t.Fatalf("challenge before response: %q, %v", challenge, err)
	}
	if _, err := client.Write([]byte("response")); err != nil {
		t.Fatal(err)
	}
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	response, err := io.ReadAll(app)
	if err != nil || string(response) != "response" {
		t.Fatalf("backend got: %q %v", response, err)
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("relay did not finish")
	}
}

// legacyCopyRelay is the v0.5.5 ordinary relay body: first completed io.Copy
// ends the handler; the caller then Close()s both endpoints.
func legacyCopyRelay(a, b net.Conn) {
	done := make(chan error, 2)
	go func() { _, err := io.Copy(a, b); done <- err }()
	go func() { _, err := io.Copy(b, a); done <- err }()
	<-done
}

func TestRelayYamuxCompatibleWithLegacyPeer(t *testing.T) {
	for _, which := range []string{"old-ingress", "old-egress"} {
		t.Run(which, func(t *testing.T) {
			client, peer := rawYamuxPair(t)
			app, local := tcpPair(t)
			backend, target := tcpPair(t)
			done := make(chan struct{}, 2)
			first, second := Relay, Relay
			if which == "old-ingress" {
				first = legacyCopyRelay
			} else {
				second = legacyCopyRelay
			}
			start := func(f func(net.Conn, net.Conn), a, b net.Conn) {
				defer func() { done <- struct{}{} }()
				defer a.Close()
				defer b.Close()
				f(a, b)
			}
			go start(first, local, client)
			go start(second, target, peer)
			payload := []byte("a regular mixed-version request")
			errs := make(chan error, 1)
			go func() {
				got := make([]byte, len(payload))
				_, err := io.ReadFull(backend, got)
				if err == nil && string(got) == string(payload) {
					_, err = backend.Write(got)
				} else if err == nil {
					err = io.ErrUnexpectedEOF
				}
				errs <- err
			}()
			if _, err := app.Write(payload); err != nil {
				t.Fatal(err)
			}
			got := make([]byte, len(payload))
			if _, err := io.ReadFull(app, got); err != nil || string(got) != string(payload) {
				t.Fatalf("mixed reply %q, %v", got, err)
			}
			if err := <-errs; err != nil {
				t.Fatal(err)
			}
			app.Close()
			backend.Close()
			for range 2 {
				select {
				case <-done:
				case <-time.After(time.Second):
					t.Fatal("mixed-version relay did not close")
				}
			}
		})
	}
}
