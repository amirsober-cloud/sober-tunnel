package ingress

import (
	"io"
	"net"
	"testing"
	"time"
)

func TestSocksRejectsUnadvertisedNoAuthMethod(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	done := make(chan error, 1)
	go func() { defer server.Close(); _, _, err := readSocksRequest(server); done <- err }()
	client.SetDeadline(time.Now().Add(time.Second))
	if _, err := client.Write([]byte{5, 1, 2}); err != nil {
		t.Fatal(err)
	}
	var b [2]byte
	if _, err := io.ReadFull(client, b[:]); err != nil {
		t.Fatal(err)
	}
	if b != [2]byte{5, 0xff} {
		t.Fatalf("server negotiated unadvertised method: %x", b)
	}
	if err := <-done; err == nil {
		t.Fatal("incompatible authentication was accepted")
	}
}
