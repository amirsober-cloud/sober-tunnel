package cmd

import (
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/config"
	"testing"
)

func TestSmallMuxStreamWindowWarningScope(t *testing.T) {
	for _, tc := range []struct {
		transport     config.TransportType
		version, size int
		want          bool
	}{
		{config.TCPMUX, 0, 65536, true}, {config.TCPMUX, 2, 65536, true}, {config.TCPMUX, 1, 65536, false},
		{config.TCPMUX, 2, 2 << 20, false}, {config.TCPMUX, 2, 256 << 10, false},
		{config.WSMUX, 0, 65536, false}, {config.WSMUX, 2, 65536, true}, {config.WSSMUX, 2, 65536, true},
		{config.WSSMUX, 1, 65536, false}, {config.TCP, 2, 65536, false}, {config.QUIC, 2, 65536, false}, {config.KCP, 2, 65536, false},
		{config.TCPMUX, 2, 0, false},
	} {
		if got := smallMuxStreamBuffer(tc.transport, tc.version, tc.size); got != tc.want {
			t.Errorf("%s mux v%d %d: warning=%t want=%t", tc.transport, tc.version, tc.size, got, tc.want)
		}
	}
}
