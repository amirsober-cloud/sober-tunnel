package protocol

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"testing"
)

func TestGradualFrameRead(t *testing.T) {
	for _, n := range []int{32768, 65536 - 14, 65536, 200000, MaxFrameSize - 14} {
		f := &Frame{Version: Version1, Payload: bytes.Repeat([]byte{7}, n)}
		var wire bytes.Buffer
		if err := WriteFrame(&wire, f); err != nil {
			t.Fatal(err)
		}
		got, err := ReadFrame(&wire)
		if err != nil || !bytes.Equal(got.Payload, f.Payload) {
			t.Fatalf("size %d: %v", n, err)
		}
	}
	data := make([]byte, 14)
	data[0] = Version1
	binary.BigEndian.PutUint32(data[10:], MaxFrameSize)
	if _, err := Decode(data); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("bad payload size: %v", err)
	}
}

func BenchmarkIncompleteFrame(b *testing.B) {
	header := binary.BigEndian.AppendUint32(nil, MaxFrameSize)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := ReadFrame(bytes.NewReader(header)); err == nil {
			b.Fatal("accepted incomplete frame")
		}
	}
}

func BenchmarkReadFrame32K(b *testing.B) {
	var wire bytes.Buffer
	if err := WriteFrame(&wire, &Frame{Version: Version1, Payload: make([]byte, 32<<10)}); err != nil {
		b.Fatal(err)
	}
	b.SetBytes(32 << 10)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := ReadFrame(bytes.NewReader(wire.Bytes())); err != nil {
			b.Fatal(err)
		}
	}
}
