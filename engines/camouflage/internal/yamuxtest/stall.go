package yamuxtest

import (
	"bytes"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hashicorp/yamux"
)

const pause = 15 * time.Second

type stalledConn struct {
	net.Conn
	armed atomic.Bool
}

func (c *stalledConn) Write(p []byte) (int, error) {
	if c.armed.CompareAndSwap(true, false) {
		time.Sleep(pause)
	}
	return c.Conn.Write(p)
}

// CheckWriteStall pauses the underlying writer only after a successful
// transfer on the same stream. The peer uses a plain Yamux configuration.
func CheckWriteStall(t *testing.T, cfg *yamux.Config, upload bool) {
	t.Helper()
	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()
	defer serverConn.Close()
	gate := &stalledConn{}
	clientCfg, serverCfg := yamux.DefaultConfig(), yamux.DefaultConfig()
	if upload {
		gate.Conn = clientConn
		clientConn, clientCfg = gate, cfg
	} else {
		gate.Conn = serverConn
		serverConn, serverCfg = gate, cfg
	}
	client, err := yamux.Client(clientConn, clientCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	server, err := yamux.Server(serverConn, serverCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	writer, err := client.OpenStream()
	if err != nil {
		t.Fatal(err)
	}
	reader, err := server.AcceptStream()
	if err != nil {
		t.Fatal(err)
	}
	if !upload {
		writer, reader = reader, writer
	}
	if err := reader.SetReadDeadline(time.Now().Add(35 * time.Second)); err != nil {
		t.Fatal(err)
	}
	for block := range 2 {
		want := bytes.Repeat([]byte{byte(block), 0x55, 0xaa, 0xff}, 16384)
		got := make([]byte, len(want))
		done := make(chan error, 1)
		go func() {
			_, err := io.ReadFull(reader, got)
			done <- err
		}()
		gate.armed.Store(block == 1)
		start := time.Now()
		n, err := writer.Write(want)
		elapsed := time.Since(start)
		if err != nil || n != len(want) {
			t.Fatalf("block %d after %v: wrote %d bytes, error %v", block, elapsed, n, err)
		}
		if block == 1 && elapsed < pause {
			t.Fatalf("write missed stall: %v", elapsed)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("block %d corrupted", block)
		}
	}
}

// CheckDisconnect closes the remote TCP socket after a successful transfer.
// A real disconnect should wake the session well before the write timeout.
func CheckDisconnect(t *testing.T, cfg *yamux.Config, upload bool) {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	local, err := net.DialTimeout("tcp4", listener.Addr().String(), 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer local.Close()
	remote, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer remote.Close()
	clientCfg, serverCfg := yamux.DefaultConfig(), yamux.DefaultConfig()
	if upload {
		clientCfg = cfg
	} else {
		serverCfg = cfg
	}
	client, err := yamux.Client(local, clientCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	server, err := yamux.Server(remote, serverCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	writer, err := client.OpenStream()
	if err != nil {
		t.Fatal(err)
	}
	reader, err := server.AcceptStream()
	if err != nil {
		t.Fatal(err)
	}
	session, peer := client, remote
	if !upload {
		writer, reader = reader, writer
		session, peer = server, local
	}
	if _, err := writer.Write([]byte("ok")); err != nil {
		t.Fatal(err)
	}
	var got [2]byte
	if _, err := io.ReadFull(reader, got[:]); err != nil || string(got[:]) != "ok" {
		t.Fatalf("initial transfer %q: %v", got, err)
	}
	if err := peer.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-session.CloseChan():
	case <-time.After(3 * time.Second):
		t.Fatal("session still open after TCP disconnect")
	}
	if n, err := writer.Write([]byte("closed")); n != 0 || err == nil {
		t.Fatalf("write after disconnect: n=%d err=%v", n, err)
	}
}
