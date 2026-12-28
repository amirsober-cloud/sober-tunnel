package core

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"testing"

	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/web"
	"github.com/sirupsen/logrus"
)

type benchmarkRelayEnd struct {
	net.Conn
	data   []byte
	offset int
}

func (c *benchmarkRelayEnd) Read(p []byte) (int, error) {
	n := copy(p, c.data[c.offset:])
	c.offset += n
	if c.offset == len(c.data) {
		return n, io.EOF
	}
	return n, nil
}
func (c *benchmarkRelayEnd) Write(p []byte) (int, error) {
	if c.offset+len(p) > len(c.data) || !bytes.Equal(p, c.data[c.offset:c.offset+len(p)]) {
		return 0, fmt.Errorf("corrupt relay bytes")
	}
	c.offset += len(p)
	return len(p), nil
}
func (c *benchmarkRelayEnd) Close() error      { return nil }
func (c *benchmarkRelayEnd) CloseWrite() error { return nil }
func BenchmarkPlainShortRelay(b *testing.B) {
	logger := logrus.New()
	logger.SetOutput(io.Discard)
	usage := &web.Usage{}
	payload := bytes.Repeat([]byte{0x29, 0x62, 0x01, 0x31}, 8192)
	source, dest := &benchmarkRelayEnd{data: payload}, &benchmarkRelayEnd{data: payload}
	b.SetBytes(32 * 1024)
	b.ReportAllocs()
	for b.Loop() {
		source.offset = 0
		dest.offset = 0
		transferData(source, dest, logger, usage, 0, false)
		if dest.offset != len(payload) {
			b.Fatal(dest.offset)
		}
	}
}
