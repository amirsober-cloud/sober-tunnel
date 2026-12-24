package tunproto

import (
	"bytes"
	"net"
	"testing"
)

func TestDatagramBufferBoundaries(t *testing.T) {
	var tx, rx DatagramBuffer
	var wire bytes.Buffer
	var first Addr
	for i, n := range []int{1200, 1350, 1400, 1452, 0, 8192, 65528, 1, 1200} {
		target := Addr{IP: net.IPv4(192, 0, 2, byte(i+1)), Port: 443}
		p := bytes.Repeat([]byte{byte(i)}, n)
		if err := tx.Write(&wire, target, p); err != nil {
			t.Fatal(err)
		}
		a, q, err := rx.Read(&wire)
		if err != nil || !a.IP.Equal(target.IP) || a.Port != 443 || !bytes.Equal(p, q) || wire.Len() != 0 {
			t.Fatalf("record %d failed: %v", i, err)
		}
		if i == 0 {
			first = a
		}
	}
	if !first.IP.Equal(net.IPv4(192, 0, 2, 1)) {
		t.Fatal("retained address changed")
	}
}

func BenchmarkDatagramFrame(b *testing.B) {
	var tx, rx DatagramBuffer
	var wire bytes.Buffer
	target := Addr{IP: net.IPv4(192, 0, 2, 1), Port: 443}
	p := bytes.Repeat([]byte{42}, 1350)
	b.SetBytes(int64(len(p)))
	b.ReportAllocs()
	for b.Loop() {
		if err := tx.Write(&wire, target, p); err != nil {
			b.Fatal(err)
		}
		_, q, err := rx.Read(&wire)
		if err != nil || !bytes.Equal(p, q) {
			b.Fatal("bad frame", err)
		}
	}
}

func TestDatagramBufferBoundedGrowth(t *testing.T) {
	var b DatagramBuffer
	growths := 0
	for n := 2049; n <= 8192; n++ {
		before := cap(b.data)
		if len(b.space(n)) != n {
			t.Fatal("wrong size")
		}
		if cap(b.data) > before {
			growths++
		}
	}
	if growths > 3 {
		t.Fatalf("too many growth allocations: %d", growths)
	}
	b.space(maxRecord + 2)
	if cap(b.data) > maxRecord+2 {
		t.Fatal("capacity exceeds record limit")
	}
}
