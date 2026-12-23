package securestream

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"testing"
)

func BenchmarkLocalStream(b *testing.B) {
	for _, size := range []int{64, 1400, 32768} {
		b.Run(fmt.Sprintf("bytes%d", size), func(b *testing.B) {
			a, z := net.Pipe()
			defer a.Close()
			defer z.Close()
			const key = "local-benchmark-only-0123456789"
			done := make(chan error, 1)
			go func() {
				defer z.Close()
				server, err := ServerHandshake(z, z, key, nil)
				buf := make([]byte, size)
				for err == nil {
					if _, err = io.ReadFull(server, buf); err == nil {
						_, err = server.Write(buf)
					}
				}
				if err == io.EOF {
					err = nil
				}
				done <- err
			}()
			client, err := ClientHandshake(a, a, key)
			if err != nil {
				b.Fatal(err)
			}
			in := bytes.Repeat([]byte{0xa5}, size)
			out := make([]byte, size)
			b.SetBytes(int64(size * 2))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if n, e := client.Write(in); e != nil || n != size {
					b.Fatal(n, e)
				}
				if _, e := io.ReadFull(client, out); e != nil {
					b.Fatal(e)
				}
			}
			b.StopTimer()
			if !bytes.Equal(in, out) {
				b.Fatal("echo mismatch")
			}
			a.Close()
			if e := <-done; e != nil && e != io.ErrClosedPipe {
				b.Fatal(e)
			}
		})
	}
}
