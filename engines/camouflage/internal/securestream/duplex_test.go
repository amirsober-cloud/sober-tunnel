package securestream

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"testing"
	"time"
)

// Exercise independent read/write scratch while a frame is still partially read.
func TestDuplexFrameAccounting(t *testing.T) {
	const key = "test-duplex-frame-accounting"
	c, s, err := handshakePair(t, key, key, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	defer s.Close()
	deadline := time.Now().Add(10 * time.Second)
	for _, conn := range []net.Conn{c, s} {
		if err := conn.SetDeadline(deadline); err != nil {
			t.Fatal(err)
		}
	}
	sizes := []int{1, 64, 1400, 2047, 2048, 8191, 8192, 16382, 16383, 16384, 32768, 17}
	var payload [2][]byte
	for d := range payload {
		for _, n := range sizes {
			for j := 0; j < n; j++ {
				payload[d] = append(payload[d], byte(j*17+n+d))
			}
		}
	}
	sent, received := sentBytes.Load(), receivedBytes.Load()
	done := make(chan error, 4)
	for d, conn := range []net.Conn{c, s} {
		go func() {
			p := payload[d]
			for _, n := range sizes {
				count, err := conn.Write(p[:n])
				if err != nil || count != n {
					done <- fmt.Errorf("write %d of %d, error %v", count, n, err)
					return
				}
				p = p[n:]
			}
			done <- nil
		}()
		go func() {
			want := payload[1-d]
			buf := make([]byte, 97)
			for len(want) > 0 {
				part := buf[:min(len(buf), len(want))]
				if _, err := io.ReadFull(conn, part); err != nil {
					done <- err
					return
				}
				if !bytes.Equal(part, want[:len(part)]) {
					done <- fmt.Errorf("direction %d mismatch with %d bytes left", d, len(want))
					return
				}
				want = want[len(part):]
			}
			done <- nil
		}()
	}
	for range 4 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	want := uint64(len(payload[0]) + len(payload[1]))
	if tx, rx := sentBytes.Load()-sent, receivedBytes.Load()-received; tx != want || rx != want {
		t.Fatalf("sent %d received %d, expected %d each", tx, rx, want)
	}
}
