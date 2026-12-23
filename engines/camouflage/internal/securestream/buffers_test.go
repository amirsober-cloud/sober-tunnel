package securestream

import (
	"bytes"
	"io"
	"net"
	"testing"
)

var benchIdle *SecureConn

func BenchmarkIdleBuffers(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		benchIdle = newSecureConn(nil, nil)
	}
	benchIdle = nil
}

func BenchmarkPartialReads(b *testing.B) {
	a, z := net.Pipe()
	defer a.Close()
	defer z.Close()
	const token = "test-stream-benchmark-token"
	done := make(chan error, 1)
	go func() {
		defer z.Close()
		server, err := ServerHandshake(z, z, token, nil)
		payload := bytes.Repeat([]byte{0x61}, 1400)
		for err == nil {
			_, err = server.Write(payload)
		}
		done <- err
	}()
	client, err := ClientHandshake(a, a, token)
	if err != nil {
		b.Fatal(err)
	}
	buf := make([]byte, 1400)
	b.SetBytes(1400)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := io.ReadFull(client, buf[:64]); err != nil {
			b.Fatal(err)
		}
		if _, err := io.ReadFull(client, buf[64:]); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	if !bytes.Equal(buf, bytes.Repeat([]byte{0x61}, 1400)) {
		b.Fatal("bad frame")
	}
	a.Close()
	<-done
}

func TestBufferGrowth(t *testing.T) {
	c, s, err := handshakePair(t, "shared-secret-token", "shared-secret-token", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	defer s.Close()
	if c.payBuf != nil || s.frameBf != nil || cap(c.frameBf) > 2048 || cap(s.payBuf) > 2048 {
		t.Fatal("eager allocation")
	}
	for _, n := range []int{64, 1400, 2048, 8192, maxChunk, maxChunk + 1, 123} {
		payload := bytes.Repeat([]byte{byte(n)}, n)
		done := make(chan error, 1)
		go func() { _, err := c.Write(payload); done <- err }()
		got := make([]byte, n)
		if _, err := io.ReadFull(s, got[:1]); err != nil {
			t.Fatal(err)
		}
		if count, err := s.Read(nil); count != 0 || err != nil {
			t.Fatal(count, err)
		}
		if _, err := io.ReadFull(s, got[1:]); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, payload) {
			t.Fatalf("corrupt payload size %d", n)
		}
		if n == 1400 && (cap(c.frameBf) > 2048 || cap(s.payBuf) > 2048) {
			t.Fatal("premature growth")
		}
	}
}
