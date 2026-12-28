package tunproto

import (
	"bytes"
	"net"
	"testing"
)

func BenchmarkSocksReply(b *testing.B) {
	a := Addr{IP: net.IPv4(192, 0, 2, 1), Port: 443}
	p := bytes.Repeat([]byte{42}, 1350)
	b.SetBytes(int64(len(p)))
	b.ReportAllocs()
	var out []byte
	for b.Loop() {
		out = BuildSocksUDPHeaderInto(out, a, p)
		if len(out) != 1360 || !bytes.Equal(out[10:], p) {
			b.Fatal("bad reply")
		}
	}
}

func TestSocksReplyBufferReuse(t *testing.T) {
	addresses := []Addr{{IP: net.IPv4(192, 0, 2, 9), Port: 53}, {IP: net.ParseIP("2001:db8::9"), Port: 443}, {Domain: "example.test", Port: 123}}
	var out []byte
	for _, size := range []int{1350, 0, 65000, 1, 1200, 42} {
		for _, a := range addresses {
			if len(out) >= 3 {
				out[0], out[1], out[2] = 1, 2, 3
			}
			p := bytes.Repeat([]byte{byte(size)}, size)
			out = BuildSocksUDPHeaderInto(out, a, p)
			if !bytes.Equal(out[:3], []byte{0, 0, 0}) {
				t.Fatal("stale header")
			}
			got, off, err := ParseSocksUDPHeader(out)
			if err != nil || got.HostPort() != a.HostPort() || !bytes.Equal(out[off:], p) {
				t.Fatal("reply corrupted", err)
			}
		}
	}
	if cap(out) > 65538 {
		t.Fatalf("unexpected buffer cap %d", cap(out))
	}
}
